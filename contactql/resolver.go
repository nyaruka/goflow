package contactql

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nyaruka/gocommon/i18n"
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

// the rules for a fixed attribute, which drive validation and inspection of conditions on it
type attribute struct {
	valueType  assets.FieldType
	noSetCheck bool // can't be checked for being set or not set
	noGroups   bool // can't be used in a query based group

	// checks the value of a contains condition, nil if they aren't supported
	checkContains func(value string) *QueryError

	// optional additional check of the value of a condition which isn't a set check
	checkValue func(value string, resolver Resolver) *QueryError
}

var attributes = map[string]attribute{
	AttributeUUID:       {valueType: assets.FieldTypeText, noSetCheck: true},
	AttributeID:         {valueType: assets.FieldTypeText, noSetCheck: true, noGroups: true, checkValue: checkIDValue},
	AttributeRef:        {valueType: assets.FieldTypeText, noSetCheck: true, noGroups: true},
	AttributeName:       {valueType: assets.FieldTypeText, checkContains: checkNameContains},
	AttributeStatus:     {valueType: assets.FieldTypeText, noSetCheck: true, noGroups: true, checkValue: checkStatusValue},
	AttributeLanguage:   {valueType: assets.FieldTypeText, checkValue: checkLanguageValue},
	AttributeEmail:      {valueType: assets.FieldTypeText, checkContains: checkEmailContains},
	AttributeURN:        {valueType: assets.FieldTypeText, checkContains: checkURNContains},
	AttributeGroup:      {valueType: assets.FieldTypeText, noGroups: true, checkValue: checkGroupValue},
	AttributeFlow:       {valueType: assets.FieldTypeText, noGroups: true, checkValue: checkFlowValue},
	AttributeHistory:    {valueType: assets.FieldTypeText, noGroups: true, checkValue: checkFlowValue},
	AttributeTicket:     {valueType: assets.FieldTypeText, checkValue: checkTicketValue},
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

func checkNameContains(value string) *QueryError {
	if len(tokenizeNameValue(value)) == 0 {
		return NewQueryError(ErrInvalidPartialName, fmt.Sprintf("contains operator on name requires token of minimum length %d", minNameTokenContainsLength)).WithExtra("min_token_length", strconv.Itoa(minNameTokenContainsLength))
	}
	return nil
}

func checkURNContains(value string) *QueryError {
	if len(value) < minURNContainsLength {
		return NewQueryError(ErrInvalidPartialURN, fmt.Sprintf("contains operator on URN requires value of minimum length %d", minURNContainsLength)).WithExtra("min_value_length", strconv.Itoa(minURNContainsLength))
	}
	return nil
}

func checkEmailContains(value string) *QueryError {
	if len(value) < minURNContainsLength {
		return NewQueryError(ErrInvalidPartialEmail, fmt.Sprintf("contains operator on email requires value of minimum length %d", minURNContainsLength)).WithExtra("min_value_length", strconv.Itoa(minURNContainsLength))
	}
	return nil
}

func checkIDValue(value string, resolver Resolver) *QueryError {
	// IDs are integers in the index, so anything else would make for an invalid search
	if _, err := strconv.ParseInt(value, 10, 64); err != nil {
		return NewQueryError(ErrInvalidNumber, fmt.Sprintf("'%s' is not a valid contact ID", value)).WithExtra("value", value)
	}
	return nil
}

func checkStatusValue(value string, resolver Resolver) *QueryError {
	val := strings.ToLower(value)
	if val != "active" && val != "blocked" && val != "stopped" && val != "archived" {
		return NewQueryError(ErrInvalidStatus, fmt.Sprintf("'%s' is not a valid contact status", value)).WithExtra("value", value)
	}
	return nil
}

func checkLanguageValue(value string, resolver Resolver) *QueryError {
	if value != "" {
		if _, err := i18n.ParseLanguage(value); err != nil {
			return NewQueryError(ErrInvalidLanguage, fmt.Sprintf("'%s' is not a valid language code", value)).WithExtra("value", value)
		}
	}
	return nil
}

func checkGroupValue(value string, resolver Resolver) *QueryError {
	if resolver != nil && resolver.ResolveGroup(value) == nil {
		return NewQueryError(ErrInvalidGroup, fmt.Sprintf("'%s' is not a valid group name", value)).WithExtra("value", value)
	}
	return nil
}

func checkFlowValue(value string, resolver Resolver) *QueryError {
	if resolver != nil && resolver.ResolveFlow(value) == nil {
		return NewQueryError(ErrInvalidFlow, fmt.Sprintf("'%s' is not a valid flow name", value)).WithExtra("value", value)
	}
	return nil
}

func checkTicketValue(value string, resolver Resolver) *QueryError {
	val := strings.ToLower(value)
	if val != "pending" && val != "open" {
		return NewQueryError(ErrInvalidTicketStatus, fmt.Sprintf("'%s' is not a valid ticket status", value)).WithExtra("value", value)
	}
	return nil
}
