package es

import (
	"fmt"
	"strings"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/elastic"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/contactql"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/utils/obfuscate"
)

// AssetMapper is used to map engine assets to however ES identifies them
type AssetMapper interface {
	Flow(assets.Flow) int64
	Group(assets.Group) int64
}

// Converter converts contactql queries and sorts to Elasticsearch queries and sorts
type Converter struct {
	env         envs.Environment
	assets      AssetMapper
	uuidAsDocID bool // if true, _id is UUID and id is db ID; if false, _id is db ID and uuid is a field
}

// NewConverter creates a new Converter
func NewConverter(env envs.Environment, assets AssetMapper, uuidAsDocID bool) *Converter {
	return &Converter{env: env, assets: assets, uuidAsDocID: uuidAsDocID}
}

// we store contact status in elastic as single char codes
var contactStatusCodes = map[string]string{
	"active":   "A",
	"blocked":  "B",
	"stopped":  "S",
	"archived": "V",
}

// Query converts a contactql query to an Elastic query
func (c *Converter) Query(query *contactql.ContactQuery) elastic.Query {
	if query.Resolver() == nil {
		panic("can only convert queries parsed with a resolver")
	}

	return c.nodeToElastic(query.Resolver(), query.Root())
}

func (c *Converter) nodeToElastic(resolver contactql.Resolver, node contactql.QueryNode) elastic.Query {
	switch n := node.(type) {
	case *contactql.BoolCombination:
		return c.boolCombination(resolver, n)
	case *contactql.Condition:
		return c.condition(resolver, n)
	default:
		panic(fmt.Sprintf("unsupported node type: %T", n))
	}
}

func (c *Converter) boolCombination(resolver contactql.Resolver, combination *contactql.BoolCombination) elastic.Query {
	queries := make([]elastic.Query, len(combination.Children()))
	for i, child := range combination.Children() {
		queries[i] = c.nodeToElastic(resolver, child)
	}

	if combination.Operator() == contactql.BoolOperatorAnd {
		return elastic.All(queries...)
	}

	return elastic.Any(queries...)
}

func (c *Converter) condition(resolver contactql.Resolver, cond *contactql.Condition) elastic.Query {
	switch cond.PropertyType() {
	case contactql.PropertyTypeField:
		return c.fieldCondition(resolver, cond)
	case contactql.PropertyTypeAttribute:
		return c.attributeCondition(resolver, cond)
	case contactql.PropertyTypeURN:
		return c.schemeCondition(cond)
	default:
		panic(fmt.Sprintf("unsupported property type: %s", cond.PropertyType()))
	}
}

func (c *Converter) fieldCondition(resolver contactql.Resolver, cond *contactql.Condition) elastic.Query {
	field := resolver.ResolveField(cond.PropertyKey())
	fieldType := field.Type()
	fieldQuery := elastic.Term("fields.field", field.UUID())

	if cond.IsSetCheck() {
		return setCheck(cond, elastic.Nested("fields", elastic.All(fieldQuery, elastic.Exists("fields."+string(fieldType)))))
	}

	if fieldType == assets.FieldTypeText {
		value := strings.ToLower(cond.Value())

		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Nested("fields", elastic.All(fieldQuery, elastic.Term("fields.text", value)))
		case contactql.OpNotEqual:
			query := elastic.All(fieldQuery, elastic.Term("fields.text", value), elastic.Exists("fields.text"))
			return elastic.Not(elastic.Nested("fields", query))
		default:
			panic(fmt.Sprintf("unsupported text field operator: %s", cond.Operator()))
		}

	} else if fieldType == assets.FieldTypeNumber {
		value, _ := cond.ValueAsNumber()
		var query elastic.Query

		switch cond.Operator() {
		case contactql.OpEqual:
			query = elastic.Match("fields.number", value)
		case contactql.OpNotEqual:
			return elastic.Not(
				elastic.Nested("fields",
					elastic.All(fieldQuery, elastic.Match("fields.number", value)),
				),
			)
		case contactql.OpGreaterThan:
			query = elastic.GreaterThan("fields.number", value)
		case contactql.OpGreaterThanOrEqual:
			query = elastic.GreaterThanOrEqual("fields.number", value)
		case contactql.OpLessThan:
			query = elastic.LessThan("fields.number", value)
		case contactql.OpLessThanOrEqual:
			query = elastic.LessThanOrEqual("fields.number", value)
		default:
			panic(fmt.Sprintf("unsupported number field operator: %s", cond.Operator()))
		}

		return elastic.Nested("fields", elastic.All(fieldQuery, query))

	} else if fieldType == assets.FieldTypeDatetime {
		query := elastic.Nested("fields", elastic.All(fieldQuery, c.dayQuery(cond, "fields.datetime")))
		if cond.Operator() == contactql.OpNotEqual {
			return elastic.Not(query)
		}
		return query

	} else if fieldType == assets.FieldTypeState || fieldType == assets.FieldTypeDistrict || fieldType == assets.FieldTypeWard {
		value := strings.ToLower(cond.Value())
		name := fmt.Sprintf("fields.%s_keyword", string(fieldType))

		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Nested("fields", elastic.All(fieldQuery, elastic.Term(name, value)))
		case contactql.OpNotEqual:
			return elastic.Not(
				elastic.Nested("fields",
					elastic.All(elastic.Term(name, value), elastic.Exists(name)),
				),
			)
		default:
			panic(fmt.Sprintf("unsupported location field operator: %s", cond.Operator()))
		}
	}

	panic(fmt.Sprintf("unsupported field type: %s", fieldType))
}

func (c *Converter) attributeCondition(resolver contactql.Resolver, cond *contactql.Condition) elastic.Query {
	key := cond.PropertyKey()
	value := strings.ToLower(cond.Value())

	// an empty name or language counts as not set
	if cond.IsSetCheck() && (key == contactql.AttributeName || key == contactql.AttributeLanguage) {
		return setCheck(cond, elastic.All(elastic.Exists(key), elastic.Not(elastic.Term(fmt.Sprintf("%s.keyword", key), ""))))
	}

	switch cond.PropertyKey() {
	case contactql.AttributeUUID:
		if c.uuidAsDocID {
			return c.docQuery(cond, value)
		}
		return textAttributeQuery(cond, "uuid", strings.ToLower)
	case contactql.AttributeID:
		if c.uuidAsDocID {
			return textAttributeQuery(cond, "id", strings.ToLower)
		}
		return c.docQuery(cond, value)
	case contactql.AttributeRef:
		value, _ := obfuscate.DecodeID(cond.Value(), c.env.ObfuscationKey()) // if can't be decoded value will be zero which is fine and just means no match

		if c.uuidAsDocID {
			return textAttributeQuery(cond, "id", func(string) string { return fmt.Sprint(value) })
		}
		return c.docQuery(cond, fmt.Sprint(value))
	case contactql.AttributeName:
		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Term("name.keyword", cond.Value())
		case contactql.OpNotEqual:
			return elastic.Not(elastic.Term("name.keyword", cond.Value()))
		case contactql.OpContains:
			return elastic.Match("name", value)
		default:
			panic(fmt.Sprintf("unsupported name attribute operator: %s", cond.Operator()))
		}
	case contactql.AttributeStatus:
		return textAttributeQuery(cond, "status", func(v string) string {
			return contactStatusCodes[strings.ToLower(v)]
		})
	case contactql.AttributeLanguage:
		return textAttributeQuery(cond, "language", strings.ToLower)
	case contactql.AttributeEmail:
		if cond.IsSetCheck() {
			return setCheck(cond, elastic.Exists("email"))
		}

		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Term("email.keyword", value)
		case contactql.OpNotEqual:
			return elastic.Not(elastic.Term("email.keyword", value))
		case contactql.OpContains:
			return elastic.MatchPhrase("email", value)
		default:
			panic(fmt.Sprintf("unsupported email attribute operator: %s", cond.Operator()))
		}
	case contactql.AttributeCreatedOn:
		return c.dateAttributeQuery(cond, "created_on")
	case contactql.AttributeLastSeenOn:
		if cond.IsSetCheck() {
			return setCheck(cond, elastic.Exists("last_seen_on"))
		}
		return c.dateAttributeQuery(cond, "last_seen_on")
	case contactql.AttributeURN:
		value := strings.ToLower(cond.Value())

		if cond.IsSetCheck() {
			return setCheck(cond, elastic.Nested("urns", elastic.Exists("urns.path")))
		}

		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Nested("urns", elastic.Term("urns.path.keyword", value))
		case contactql.OpNotEqual:
			return elastic.Not(elastic.Nested("urns", elastic.Term("urns.path.keyword", value)))
		case contactql.OpContains:
			return elastic.Nested("urns", elastic.MatchPhrase("urns.path", value))
		default:
			panic(fmt.Sprintf("unsupported URN attribute operator: %s", cond.Operator()))
		}
	case contactql.AttributeGroup:
		if cond.IsSetCheck() {
			return setCheck(cond, elastic.Exists("group_ids"))
		}

		group := cond.ValueAsGroup(resolver)

		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Term("group_ids", c.assets.Group(group))
		case contactql.OpNotEqual:
			return elastic.Not(elastic.Term("group_ids", c.assets.Group(group)))
		default:
			panic(fmt.Sprintf("unsupported group attribute operator: %s", cond.Operator()))
		}
	case contactql.AttributeFlow, contactql.AttributeHistory:
		fieldName := "flow_id"
		if cond.PropertyKey() == contactql.AttributeHistory {
			fieldName = "flow_history_ids"
		}

		if cond.IsSetCheck() {
			return setCheck(cond, elastic.Exists(fieldName))
		}

		flow := cond.ValueAsFlow(resolver)

		switch cond.Operator() {
		case contactql.OpEqual:
			return elastic.Term(fieldName, c.assets.Flow(flow))
		case contactql.OpNotEqual:
			return elastic.Not(elastic.Term(fieldName, c.assets.Flow(flow)))
		default:
			panic(fmt.Sprintf("unsupported flow attribute operator: %s", cond.Operator()))
		}
	case contactql.AttributeTicket:
		if cond.IsSetCheck() {
			return setCheck(cond, elastic.Exists("ticket"))
		}

		return textAttributeQuery(cond, "ticket", strings.ToLower)
	default:
		panic(fmt.Sprintf("unsupported contact attribute: %s", key))
	}
}

func (c *Converter) schemeCondition(cond *contactql.Condition) elastic.Query {
	key := cond.PropertyKey()
	value := strings.ToLower(cond.Value())

	if cond.IsSetCheck() {
		return setCheck(cond, elastic.Nested("urns", elastic.All(elastic.Term("urns.scheme", key), elastic.Exists("urns.path"))))
	}

	switch cond.Operator() {
	case contactql.OpEqual:
		return elastic.Nested("urns", elastic.All(elastic.Term("urns.path.keyword", value), elastic.Term("urns.scheme", key)))
	case contactql.OpNotEqual:
		return elastic.Not(elastic.Nested("urns", elastic.All(elastic.Term("urns.path.keyword", value), elastic.Term("urns.scheme", key))))
	case contactql.OpContains:
		return elastic.Nested("urns", elastic.All(elastic.MatchPhrase("urns.path", value), elastic.Term("urns.scheme", key)))
	default:
		panic(fmt.Sprintf("unsupported scheme operator: %s", cond.Operator()))
	}
}

// docQuery queries the _id field using elastic.Ids
func (c *Converter) docQuery(cond *contactql.Condition, value string) elastic.Query {
	switch cond.Operator() {
	case contactql.OpEqual:
		return elastic.Ids(value)
	case contactql.OpNotEqual:
		return elastic.Not(elastic.Ids(value))
	default:
		panic(fmt.Sprintf("unsupported _id operator: %s", cond.Operator()))
	}
}

func (c *Converter) dateAttributeQuery(cond *contactql.Condition, name string) elastic.Query {
	query := c.dayQuery(cond, name)
	if cond.Operator() == contactql.OpNotEqual {
		return elastic.Not(query)
	}
	return query
}

// dayQuery compares a datetime property against the day the condition's value falls on. For != it returns the same
// query as for =, since where the negation goes depends on how the caller nests it.
func (c *Converter) dayQuery(cond *contactql.Condition, name string) elastic.Query {
	value, _ := cond.ValueAsDate(c.env)
	start, end := dates.DayToUTCRange(value, value.Location())

	switch cond.Operator() {
	case contactql.OpEqual, contactql.OpNotEqual:
		return elastic.Between(name, start, end)
	case contactql.OpGreaterThan:
		return elastic.GreaterThanOrEqual(name, end)
	case contactql.OpGreaterThanOrEqual:
		return elastic.GreaterThanOrEqual(name, start)
	case contactql.OpLessThan:
		return elastic.LessThan(name, start)
	case contactql.OpLessThanOrEqual:
		return elastic.LessThan(name, end)
	default:
		panic(fmt.Sprintf("unsupported %s operator: %s", name, cond.Operator()))
	}
}

// setCheck converts a condition testing whether a property is set, given the query matching contacts who have it set
func setCheck(cond *contactql.Condition, isSet elastic.Query) elastic.Query {
	if cond.Operator() == contactql.OpEqual {
		return elastic.Not(isSet)
	}
	return isSet
}

func textAttributeQuery(c *contactql.Condition, name string, tx func(string) string) elastic.Query {
	value := tx(c.Value())

	switch c.Operator() {
	case contactql.OpEqual:
		return elastic.Term(name, value)
	case contactql.OpNotEqual:
		return elastic.Not(elastic.Term(name, value))
	default:
		panic(fmt.Sprintf("unsupported %s attribute operator: %s", name, c.Operator()))
	}
}
