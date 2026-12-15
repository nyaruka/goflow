package utils

import (
	"cmp"
	"fmt"
)

// Set converts a slice to a set (a K > bool map)
func Set[K cmp.Ordered](s []K) map[K]bool {
	m := make(map[K]bool, len(s))
	for _, v := range s {
		m[v] = true
	}
	return m
}

// Until encoding/json/v2 there's no easy way to ensure nil slices are marshalled as empty arrays
// see https://github.com/golang/go/discussions/63397
func EnsureNonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Typed is an interface of objects that are marshalled as typed envelopes
type Typed interface {
	Type() string
}

// TypedEnvelope can be mixed into envelopes that have a type field
type TypedEnvelope struct {
	Type string `json:"type" validate:"required"`
}

// ReadTypeFromJSON reads a field called `type` from the given JSON
func ReadTypeFromJSON(data []byte) (string, error) {
	t := &TypedEnvelope{}
	if err := UnmarshalAndValidate(data, t); err != nil {
		return "", err
	}
	return t.Type, nil
}

// LookupType reads the type of the given JSON and returns what's registered for it
func LookupType[V any](registry map[string]V, data []byte) (V, error) {
	var zero V

	typeName, err := ReadTypeFromJSON(data)
	if err != nil {
		return zero, err
	}

	v, found := registry[typeName]
	if !found {
		return zero, fmt.Errorf("unknown type: '%s'", typeName)
	}
	return v, nil
}

// ReadTyped reads the given JSON into a new instance of its type, taken from a registry of constructors. A value that
// fails to unmarshal or validate is still returned alongside the error.
func ReadTyped[T any](registry map[string]func() T, data []byte) (T, error) {
	newFunc, err := LookupType(registry, data)
	if err != nil {
		var zero T
		return zero, err
	}

	t := newFunc()
	return t, UnmarshalAndValidate(data, t)
}
