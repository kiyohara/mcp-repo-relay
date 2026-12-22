package e2e

import (
	"encoding/json"
	"errors"
	"slices"
)

// failureKind is the fixed word of an AnswerFailure.
type failureKind int

const (
	// failNoAnswer: the call was sent and no answer came back.
	failNoAnswer failureKind = iota + 1
	// failRPCError: the answer is a JSON-RPC error that the row does not
	// expect.
	failRPCError
	// failToolError: the answer is a tool error that the row does not expect
	// (its status, when it could be read, is in http_status).
	failToolError
	// failToolValidation: the tool error is the one that the server makes of a
	// 422 of GitHub (isValidationError). Its text shows no status.
	failToolValidation
	// failToolFields: the tool error names the request and its status, with a
	// list of field errors (readFieldErrors; the status is in http_status).
	failToolFields
	// failToolGraphQL: the tool error is the refusal of GraphQL for a missing
	// permission (isGraphQLRefusal). GraphQL gives no HTTP status for it.
	failToolGraphQL
	// failNotRefused: the probe's tool answered instead of being refused.
	failNotRefused
	// failNotJSON: the text is not one JSON value, or one that decodeJSON
	// refuses (a key twice, or in another case).
	failNotJSON
	// failNotObject and failNotArray: the JSON value is of another type.
	failNotObject
	failNotArray
	// failKeyMissing, failKeyType and failKeyValue: a field that the reader
	// reads is missing, of another JSON type, or of a value that the reader
	// does not take.
	failKeyMissing
	failKeyType
	failKeyValue
	// failCount: the count of the answer and its list do not agree.
	failCount
	// failItem: an element of a list is not of the type of the list.
	failItem
	// failNoMatch: the answer was read, and does not show what the row needs.
	failNoMatch
	// failUnreadable: any other answer that could not be read.
	failUnreadable
)

var failureWords = map[failureKind]string{
	failNoAnswer:   "no-answer",
	failRPCError:   "rpc-error",
	failToolError:  "tool-error",
	failNotRefused: "not-refused",

	failToolValidation: "tool-error:validation",
	failToolFields:     "tool-error:field-errors",
	failToolGraphQL:    "tool-error:graphql-permission",

	failNotJSON:    "not-json",
	failNotObject:  "not-object",
	failNotArray:   "not-array",
	failKeyMissing: "key-missing",
	failKeyType:    "key-type",
	failKeyValue:   "key-value",
	failCount:      "count-mismatch",
	failItem:       "item-unreadable",
	failNoMatch:    "no-match",
	failUnreadable: "unreadable",
}

// jsonTypes are the words of the JSON types.
var jsonTypes = []string{"null", "bool", "number", "string", "array", "object"}

// AnswerFailure is why a row is an unexpected failure (README §10, D102): a
// fixed word and, for a field, its name and the JSON type found there. It is
// also the error of the readers of answers.go. The zero value is none.
//
// It never holds a byte that the upstream chose: the name of a field is the
// one that the reader looked for, and String writes only names of
// strictNames and words of jsonTypes, whatever the value holds.
type AnswerFailure struct {
	kind     failureKind
	field    string
	jsonType string
}

// String returns the fixed words: "key-type:items:null", for one.
func (f AnswerFailure) String() string {
	if f == (AnswerFailure{}) {
		return ReasonNone.String()
	}
	const unknown = "unknown"
	s, ok := failureWords[f.kind]
	if !ok {
		return unknown
	}
	known := func(list []string, w string) string {
		if slices.Contains(list, w) {
			return w
		}
		return unknown
	}
	switch f.kind {
	case failKeyMissing, failKeyValue:
		return s + ":" + known(strictNames, f.field)
	case failKeyType:
		return s + ":" + known(strictNames, f.field) + ":" + known(jsonTypes, f.jsonType)
	}
	return s
}

// Error returns a fixed text and the words of String.
func (f AnswerFailure) Error() string {
	return errUnreadable.Error() + " (" + f.String() + ")"
}

// failureOf returns the AnswerFailure of the error of a reader.
func failureOf(err error) AnswerFailure {
	var f AnswerFailure
	if errors.As(err, &f) {
		return f
	}
	return AnswerFailure{kind: failUnreadable}
}

// replyFailure returns why classify did not take the reply r (or no answer,
// err) to a call of step.
func replyFailure(step StepID, r Reply, err error) AnswerFailure {
	switch {
	case err != nil:
		return AnswerFailure{kind: failNoAnswer}
	case r.RPCError != nil:
		return AnswerFailure{kind: failRPCError}
	case r.IsError:
		return AnswerFailure{kind: toolFailure(step, r.Text)}
	}
	return AnswerFailure{kind: failNotRefused}
}

// toolFailure returns the kind of the tool error text of a call of step. A
// text of none of the known forms is failToolError.
func toolFailure(step StepID, text string) failureKind {
	if _, ok := readFieldErrors(text); ok {
		return failToolFields
	}
	switch {
	case isGraphQLRefusal(step.Tool(), text):
		return failToolGraphQL
	case isValidationError(text):
		return failToolValidation
	}
	return failToolError
}

// match returns nil when ok, and a failNoMatch otherwise.
func match(ok bool) error {
	if ok {
		return nil
	}
	return AnswerFailure{kind: failNoMatch}
}

func missing(field string) error { return AnswerFailure{kind: failKeyMissing, field: field} }

func badValue(field string) error { return AnswerFailure{kind: failKeyValue, field: field} }

func badType(field string, v any) error {
	return AnswerFailure{kind: failKeyType, field: field, jsonType: jsonTypeOf(v)}
}

// jsonTypeOf returns the word of the JSON type of v, a value of decodeJSON.
func jsonTypeOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "bool"
	case json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}
