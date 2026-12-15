package contactql

import (
	"github.com/nyaruka/goflow/assets"
)

// Fixed attributes that can be searched
const (
	AttributeUUID       = "uuid"
	AttributeID         = "id" // deprecated in favor of ref
	AttributeRef        = "ref"
	AttributeName       = "name"
	AttributeStatus     = "status"
	AttributeLanguage   = "language"
	AttributeEmail      = "email"
	AttributeURN        = "urn"
	AttributeGroup      = "group"
	AttributeFlow       = "flow"
	AttributeHistory    = "history"
	AttributeTicket     = "ticket"
	AttributeTickets    = "tickets" // deprecated, conditions on it are rewritten to ticket conditions
	AttributeCreatedOn  = "created_on"
	AttributeLastSeenOn = "last_seen_on"
)

// the rules for a fixed attribute which don't depend on the value of a condition on it
type attribute struct {
	valueType  assets.FieldType
	noSetCheck bool // can't be checked for being set or not set
	noGroups   bool // can't be used in a query based group
}

var attributes = map[string]attribute{
	AttributeUUID:       {valueType: assets.FieldTypeText, noSetCheck: true},
	AttributeID:         {valueType: assets.FieldTypeText, noSetCheck: true, noGroups: true},
	AttributeRef:        {valueType: assets.FieldTypeText, noSetCheck: true, noGroups: true},
	AttributeName:       {valueType: assets.FieldTypeText},
	AttributeStatus:     {valueType: assets.FieldTypeText, noSetCheck: true, noGroups: true},
	AttributeLanguage:   {valueType: assets.FieldTypeText},
	AttributeEmail:      {valueType: assets.FieldTypeText},
	AttributeURN:        {valueType: assets.FieldTypeText},
	AttributeGroup:      {valueType: assets.FieldTypeText, noGroups: true},
	AttributeFlow:       {valueType: assets.FieldTypeText, noGroups: true},
	AttributeHistory:    {valueType: assets.FieldTypeText, noGroups: true},
	AttributeTicket:     {valueType: assets.FieldTypeText},
	AttributeTickets:    {valueType: assets.FieldTypeNumber, noSetCheck: true},
	AttributeCreatedOn:  {valueType: assets.FieldTypeDatetime, noSetCheck: true},
	AttributeLastSeenOn: {valueType: assets.FieldTypeDatetime},
}

// AttributeType returns the value type of the given fixed attribute, or false if it's not a fixed attribute
func AttributeType(key string) (assets.FieldType, bool) {
	a, ok := attributes[key]
	return a.valueType, ok
}

// Resolver provides functions for resolving assets referenced in queries
type Resolver interface {
	ResolveField(key string) assets.Field
	ResolveGroup(name string) assets.Group
	ResolveFlow(name string) assets.Flow
}
