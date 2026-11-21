package database

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"netcatty/internal/domain"
)

type documentBackend interface {
	close() error
	objects(context.Context, string) ([]Object, bool, error)
	page(context.Context, Object, int, Filter) (Result, error)
}

type mongoBackend struct{ db *mongo.Database }

func openMongo(ctx context.Context, config domain.DatabaseConnection, dial Dial) (*mongoBackend, error) {
	opts := options.Client().SetHosts([]string{config.Address()}).SetDirect(true).
		SetConnectTimeout(timeout).SetServerSelectionTimeout(timeout).SetMaxPoolSize(2).SetAppName("Netcatty")
	if config.Username != "" {
		authDB := config.AuthDatabase
		if authDB == "" {
			authDB = config.Database
		}
		opts.SetAuth(options.Credential{Username: config.Username, Password: config.Password, AuthSource: authDB})
	}
	if config.TLS {
		opts.SetTLSConfig(tlsConfig(config.Host))
	}
	if dial != nil {
		opts.SetDialer(withSSHDeadlines(dial))
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, err
	}
	backend := &mongoBackend{db: client.Database(config.Database)}
	if err := client.Ping(ctx, nil); err != nil {
		_ = backend.close()
		return nil, err
	}
	return backend, nil
}

func (m *mongoBackend) close() error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return m.db.Client().Disconnect(ctx)
}

func (m *mongoBackend) objects(ctx context.Context, _ string) ([]Object, bool, error) {
	opts := options.ListCollections().SetNameOnly(true).SetAuthorizedCollections(true).SetBatchSize(PageSize)
	cursor, err := m.db.ListCollections(ctx, bson.D{}, opts)
	if err != nil {
		return nil, false, err
	}
	defer cursor.Close(ctx)
	var objects []Object
	more := false
	for cursor.Next(ctx) {
		if len(objects) >= objectLimit {
			more = true
			break
		}
		var item struct {
			Name string `bson:"name"`
			Type string `bson:"type"`
		}
		if err := cursor.Decode(&item); err != nil {
			return nil, false, err
		}
		objects = append(objects, Object{Name: item.Name, View: item.Type == "view"})
	}
	slices.SortFunc(objects, func(a, b Object) int { return strings.Compare(a.Name, b.Name) })
	return objects, more, cursor.Err()
}

var mongoField = regexp.MustCompile(`^[^.$\x00]+(\.[^.$\x00]+)*$`)
var errMongoFilter = errors.New("Enter a JSON object with field equality filters.")

func mongoFilter(text string) (bson.D, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return bson.D{}, nil
	}
	var filter bson.D
	input := []byte(text)
	if len(input) > 8192 || input[0] != '{' || !json.Valid(input) || bson.UnmarshalExtJSON(input, false, &filter) != nil {
		return nil, errMongoFilter
	}
	fields := make(map[string]bool, len(filter))
	for i, field := range filter {
		if !mongoField.MatchString(field.Key) || fields[field.Key] {
			return nil, errMongoFilter
		}
		fields[field.Key] = true
		switch field.Value.(type) {
		case nil, string, bool, int32, int64, float64, bson.ObjectID, bson.DateTime, bson.Decimal128:
			filter[i].Value = bson.D{{Key: "$eq", Value: field.Value}}
		default:
			return nil, errMongoFilter
		}
	}
	return filter, nil
}

func (m *mongoBackend) page(ctx context.Context, object Object, offset int, filter Filter) (Result, error) {
	query, err := mongoFilter(filter.Contains)
	if err != nil {
		return Result{}, err
	}
	opts := options.Find().SetLimit(PageSize + 1).SetBatchSize(16).SetSkip(int64(offset)).
		SetSort(bson.D{{Key: "_id", Value: 1}})
	cursor, err := m.db.Collection(object.Name).Find(ctx, query, opts)
	if err != nil {
		return Result{}, err
	}
	defer cursor.Close(ctx)
	result := Result{Columns: []string{"_id", "Document"}}
	size := 0
	for cursor.Next(ctx) {
		if len(result.Rows) == PageSize || size >= maxResultBytes {
			result.More = true
			break
		}
		doc := cursor.Current
		id, err := doc.LookupErr("_id")
		idCell := Cell{Null: true}
		if err == nil {
			if len(id.Value) <= maxCellBytes {
				idCell = makeCell(id.String(), "")
			} else {
				idCell = Cell{Truncated: true}
			}
		}
		preview := Cell{Truncated: true}
		if len(doc) <= maxResultBytes {
			data, err := bson.MarshalExtJSONIndent(doc, false, false, "", "  ")
			if err != nil {
				return Result{}, err
			}
			preview = makeCell(string(data), "")
		}
		result.Truncated = result.Truncated || idCell.Truncated || preview.Truncated
		size += len(idCell.Text) + len(preview.Text)
		result.Rows = append(result.Rows, []Cell{idCell, preview})
	}
	return result, cursor.Err()
}
