package utils_test

import (
	"testing"

	"github.com/nyaruka/goflow/utils"

	"github.com/stretchr/testify/assert"
)

func TestSet(t *testing.T) {
	assert.Equal(t, map[string]bool{}, utils.Set[string](nil))
	assert.Equal(t, map[string]bool{}, utils.Set([]string{}))
	assert.Equal(t, map[string]bool{"x": true, "y": true, "a": true}, utils.Set([]string{"a", "x", "y"}))
}

func TestReadTypeFromJSON(t *testing.T) {
	_, err := utils.ReadTypeFromJSON([]byte(`{}`))
	assert.EqualError(t, err, "field 'type' is required")

	_, err = utils.ReadTypeFromJSON([]byte(`{"type": ""}`))
	assert.EqualError(t, err, "field 'type' is required")

	typeName, err := utils.ReadTypeFromJSON([]byte(`{"thing": 2, "type": "foo"}`))
	assert.NoError(t, err)
	assert.Equal(t, "foo", typeName)
}

func TestLookupType(t *testing.T) {
	registry := map[string]int{"foo": 1, "bar": 2}

	v, err := utils.LookupType(registry, []byte(`{"type": "bar", "thing": 2}`))
	assert.NoError(t, err)
	assert.Equal(t, 2, v)

	_, err = utils.LookupType(registry, []byte(`{"type": "baz"}`))
	assert.EqualError(t, err, "unknown type: 'baz'")

	_, err = utils.LookupType(registry, []byte(`{"thing": 2}`))
	assert.EqualError(t, err, "field 'type' is required")

	_, err = utils.LookupType(registry, []byte(`{`))
	assert.Error(t, err)
}

func TestReadTyped(t *testing.T) {
	type thing struct {
		Type string `json:"type" validate:"required"`
		Name string `json:"name" validate:"required"`
	}
	registry := map[string]func() *thing{"thing": func() *thing { return &thing{} }}

	v, err := utils.ReadTyped(registry, []byte(`{"type": "thing", "name": "bob"}`))
	assert.NoError(t, err)
	assert.Equal(t, &thing{Type: "thing", Name: "bob"}, v)

	// an invalid value is still returned with the error
	v, err = utils.ReadTyped(registry, []byte(`{"type": "thing"}`))
	assert.EqualError(t, err, "field 'name' is required")
	assert.Equal(t, &thing{Type: "thing"}, v)

	v, err = utils.ReadTyped(registry, []byte(`{"type": "other"}`))
	assert.EqualError(t, err, "unknown type: 'other'")
	assert.Nil(t, v)
}
