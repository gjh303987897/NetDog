package database

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"netcatty/internal/domain"
)

type redisBackend struct{ client *redis.Client }

func openRedis(ctx context.Context, config domain.DatabaseConnection, dial Dial) (*redisBackend, error) {
	index, _ := strconv.Atoi(config.Database)
	opts := &redis.Options{
		Addr: config.Address(), Username: config.Username, Password: config.Password, DB: index,
		Protocol: 2, PoolSize: 2, MaxRetries: -1, DialerRetries: 1, DisableIdentity: true,
		DialTimeout: timeout, ReadTimeout: timeout, WriteTimeout: timeout, ContextTimeoutEnabled: true,
	}
	if config.TLS {
		opts.TLSConfig = tlsConfig(config.Host)
	}
	if dial != nil {
		route := withSSHDeadlines(dial)
		opts.Dialer = route
		if opts.TLSConfig != nil {
			opts.Dialer = func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := route(ctx, network, address)
				if err != nil {
					return nil, err
				}
				secured := tls.Client(conn, opts.TLSConfig)
				if err := secured.HandshakeContext(ctx); err != nil {
					_ = conn.Close()
					return nil, err
				}
				return secured, nil
			}
		}
	}
	client := redis.NewClient(opts)
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return &redisBackend{client: client}, nil
}

func (r *redisBackend) close() error { return r.client.Close() }

func (r *redisBackend) objects(ctx context.Context, search string) ([]Object, bool, error) {
	pattern := ""
	if search != "" {
		pattern = "*" + strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "]", `\]`).Replace(search) + "*"
	}
	seen := make(map[string]struct{})
	var cursor uint64
	var result []Object
	for rounds := 0; rounds < 32; rounds++ {
		keys, next, err := r.client.Scan(ctx, cursor, pattern, 256).Result()
		if err != nil {
			return nil, false, err
		}
		for _, key := range keys {
			if _, ok := seen[key]; !ok {
				result = append(result, Object{Name: key})
				seen[key] = struct{}{}
			}
		}
		cursor = next
		if cursor == 0 || len(result) > objectLimit {
			break
		}
	}
	slices.SortFunc(result, func(a, b Object) int { return strings.Compare(a.Name, b.Name) })
	return result[:min(objectLimit, len(result))], cursor != 0 || len(result) > objectLimit, nil
}

func redisCell(value string) Cell {
	if !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
		return Cell{Binary: true, Text: strconv.Itoa(len(value))}
	}
	return makeCell(value, "")
}

func (r *redisBackend) page(ctx context.Context, object Object, offset int, _ Filter) (Result, error) {
	key := object.Name
	kind, err := r.client.Type(ctx, key).Result()
	if err != nil {
		return Result{}, err
	}
	ttl, err := r.client.PTTL(ctx, key).Result()
	if err != nil {
		return Result{}, err
	}
	if kind == "none" || ttl == -2*time.Nanosecond {
		return Result{}, errors.New("The Redis key no longer exists.")
	}
	result := Result{ValueType: kind, TTLMillis: -1}
	if ttl >= 0 {
		result.TTLMillis = ttl.Milliseconds()
	}
	const end = PageSize
	var errPreview error
	add := func(columns ...string) {
		if len(result.Rows) >= PageSize {
			result.Truncated = true
			return
		}
		row := make([]Cell, len(columns))
		for i, value := range columns {
			row[i] = redisCell(value)
			result.Truncated = result.Truncated || row[i].Truncated
		}
		result.Rows = append(result.Rows, row)
	}
	switch kind {
	case "string":
		result.Columns = []string{"Value"}
		length, err := r.client.StrLen(ctx, key).Result()
		if err != nil {
			return Result{}, err
		}
		value, err := r.client.GetRange(ctx, key, 0, maxCellBytes-1).Result()
		if err != nil {
			return Result{}, err
		}
		if length > int64(len(value)) && !utf8.ValidString(value) {
			cut := len(value)
			for cut > max(0, len(value)-3) && !utf8.ValidString(value[:cut]) {
				cut--
			}
			value = value[:cut]
		}
		add(value)
		result.Truncated = length > int64(len(value))
		if result.Rows[0][0].Binary {
			result.Rows[0][0].Text = strconv.FormatInt(length, 10)
		} else {
			result.Rows[0][0].Truncated = result.Truncated
		}
	case "list":
		result.Columns = []string{"Index", "Value"}
		values, err := r.client.LRange(ctx, key, int64(offset), int64(offset)+end).Result()
		errPreview = err
		for i, value := range values[:min(end, len(values))] {
			add(strconv.Itoa(offset+i), value)
		}
		result.More = len(values) > end
	case "hash":
		result.Columns = []string{"Field", "Value"}
		values, cursor, err := r.client.HScan(ctx, key, 0, "", PageSize).Result()
		errPreview = err
		for i := 0; i+1 < len(values) && i < 2*(PageSize+1); i += 2 {
			add(values[i], values[i+1])
		}
		result.Truncated = result.Truncated || cursor != 0
	case "set":
		result.Columns = []string{"Member"}
		values, cursor, err := r.client.SScan(ctx, key, 0, "", PageSize).Result()
		errPreview = err
		for _, value := range values[:min(PageSize+1, len(values))] {
			add(value)
		}
		result.Truncated = result.Truncated || cursor != 0
	case "zset":
		result.Columns = []string{"Member", "Score"}
		values, err := r.client.ZRangeWithScores(ctx, key, int64(offset), int64(offset)+end).Result()
		errPreview = err
		for _, value := range values[:min(end, len(values))] {
			add(value.Member.(string), strconv.FormatFloat(value.Score, 'g', -1, 64))
		}
		result.More = len(values) > end
	case "stream":
		result.Columns = []string{"Entry ID", "Fields"}
		entries, err := r.client.XRangeN(ctx, key, "-", "+", PageSize+1).Result()
		errPreview = err
		for _, entry := range entries {
			fields, err := json.MarshalIndent(entry.Values, "", "  ")
			if err != nil {
				return Result{}, err
			}
			add(entry.ID, string(fields))
		}
	}
	if errPreview != nil {
		return Result{}, errPreview
	}
	return result, nil
}
