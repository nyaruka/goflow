package assets

// Source is a source of assets
type Source interface {
	Agents() ([]Agent, error)
	Campaigns() ([]Campaign, error)
	Channels() ([]Channel, error)
	Fields() ([]Field, error)
	FlowByUUID(FlowUUID) (Flow, error)
	FlowByName(string) (Flow, error)
	Globals() ([]Global, error)
	Groups() ([]Group, error)
	Labels() ([]Label, error)
	Models() ([]Model, error)
	Locations() ([]LocationHierarchy, error)
	Resthooks() ([]Resthook, error)
	Templates() ([]Template, error)
	Topics() ([]Topic, error)
	Users() ([]User, error)
}
