package database

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"
	oracle "github.com/sijms/go-ora/v2"

	"netdog/internal/domain"
)

type editValueKind int

const (
	unsupportedValue editValueKind = iota
	textValue
	integerValue
	unsignedValue
	floatValue
	decimalValue
	boolValue
	timeValue
)

type editableValue struct {
	kind     editValueKind
	dataType string
	value    EditValue
}

func captureEditValue(engine domain.DatabaseEngine, resultType, declaredType string, raw any) editableValue {
	dataType := strings.ToUpper(resultType)
	if dataType == "" {
		dataType = strings.ToUpper(declaredType)
	}
	dataType = strings.TrimSpace(strings.SplitN(dataType, "(", 2)[0])
	kind := editKind(engine, dataType)
	switch raw.(type) {
	case bool:
		kind = boolValue
	case int8, int16, int32, int64:
		if kind != decimalValue && kind != unsignedValue {
			kind = integerValue
		}
	case uint8, uint16, uint32, uint64:
		kind = unsignedValue
	case float32, float64:
		kind = floatValue
	case time.Time:
		kind = timeValue
	case string, []byte, nil:
		// Type information is needed to distinguish text, numbers and NULL.
	default:
		if kind != decimalValue {
			return editableValue{}
		}
	}
	if kind == unsupportedValue {
		return editableValue{}
	}
	if raw == nil {
		return editableValue{kind: kind, dataType: dataType, value: EditValue{Null: true}}
	}
	if rawBytes, ok := raw.([]byte); ok {
		raw = string(rawBytes)
	}
	if rawText, ok := raw.(string); ok && (!utf8.ValidString(rawText) || strings.ContainsRune(rawText, 0) || len(rawText) > maxCellBytes) {
		return editableValue{}
	}
	cell := makeCell(raw, dataType)
	if cell.Truncated {
		return editableValue{}
	}
	result := editableValue{kind: kind, dataType: dataType, value: EditValue{Text: cell.Text}}
	if _, err := result.bind(engine, result.value); err != nil {
		return editableValue{}
	}
	return result
}

func editKind(engine domain.DatabaseEngine, dataType string) editValueKind {
	if strings.HasPrefix(dataType, "UNSIGNED ") || strings.HasSuffix(dataType, " UNSIGNED") {
		return unsignedValue
	}
	switch dataType {
	case "CHAR", "CHARACTER", "CHARACTER VARYING", "BPCHAR", "NCHAR", "VARCHAR", "VARCHAR2", "NVARCHAR", "NVARCHAR2",
		"TEXT", "NTEXT", "TINYTEXT", "MEDIUMTEXT", "LONGTEXT", "STRING":
		return textValue
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "INTEGER", "BIGINT", "INT2", "INT4", "INT8", "YEAR":
		return integerValue
	case "UTINYINT", "USMALLINT", "UINTEGER", "UBIGINT":
		return unsignedValue
	case "NUMERIC", "DECIMAL", "NUMBER", "MONEY", "SMALLMONEY", "HUGEINT", "UHUGEINT":
		return decimalValue
	case "REAL", "FLOAT", "FLOAT4", "FLOAT8", "DOUBLE", "DOUBLE PRECISION", "BINARY_FLOAT", "BINARY_DOUBLE":
		return floatValue
	case "BOOLEAN", "BOOL":
		return boolValue
	case "BIT":
		if engine == domain.SQLServer {
			return boolValue
		}
	case "DATE", "DATETIME", "DATETIME2", "SMALLDATETIME", "DATETIMEOFFSET", "TIMESTAMP", "TIMESTAMPTZ",
		"TIMESTAMP WITH TIME ZONE", "TIMESTAMP WITHOUT TIME ZONE":
		return timeValue
	}
	return unsupportedValue
}

var (
	errEditValue = errors.New("Enter a value that matches the column type.")
	decimalText  = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
)

func (v editableValue) bind(engine domain.DatabaseEngine, value EditValue) (any, error) {
	if value.Null {
		return nil, nil
	}
	if len(value.Text) > maxCellBytes || strings.ContainsRune(value.Text, 0) || !utf8.ValidString(value.Text) {
		return nil, errors.New("Enter valid text up to 4,096 bytes.")
	}
	text := strings.TrimSpace(value.Text)
	switch v.kind {
	case textValue:
		if engine == domain.Oracle && value.Text == "" {
			return nil, errors.New("Oracle treats an empty string as NULL. Select NULL instead.")
		}
		return value.Text, nil
	case integerValue:
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, nil
		}
	case unsignedValue:
		if n, err := strconv.ParseUint(text, 10, 64); err == nil {
			return n, nil
		}
	case floatValue:
		if n, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n, nil
		}
	case decimalValue:
		if !decimalText.MatchString(text) {
			break
		}
		switch engine {
		case domain.Oracle:
			return bindOracleNumber(text)
		case domain.PostgreSQL:
			var number pgtype.Numeric
			if err := number.Scan(text); err == nil {
				return number, nil
			}
		default:
			return text, nil
		}
	case boolValue:
		switch strings.ToLower(text) {
		case "true", "1":
			return true, nil
		case "false", "0":
			return false, nil
		}
	case timeValue:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", time.DateOnly} {
			if date, err := time.Parse(layout, text); err == nil {
				return date, nil
			}
		}
	}
	return nil, errEditValue
}

func bindOracleNumber(text string) (*oracle.Number, error) {
	var value pgtype.Numeric
	if err := value.Scan(strings.TrimPrefix(text, "+")); err != nil {
		return nil, errEditValue
	}
	digits := strings.TrimPrefix(value.Int.String(), "-")
	coefficient := strings.TrimRight(digits, "0")
	if coefficient == "" {
		return oracle.NewNumberFromInt64(0)
	}
	exponent := int(value.Exp) + len(digits) - 1
	if len(coefficient) > 38 || exponent < -130 || exponent > 125 {
		return nil, errEditValue
	}
	if value.Int.Sign() < 0 {
		coefficient = "-" + coefficient
	}
	scale := int(value.Exp) + len(digits) - len(strings.TrimPrefix(coefficient, "-"))
	return oracle.NewNumberFromString(coefficient + "e" + strconv.Itoa(scale))
}
