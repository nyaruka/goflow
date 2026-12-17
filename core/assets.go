package core

// Assets provides access to the asset types used by the domain model. The flow engine extends this
// with access to flow definitions as flows.SessionAssets.
type Assets interface {
	Agents() *AgentAssets
	Campaigns() *CampaignAssets
	Channels() *ChannelAssets
	Fields() *FieldAssets
	Globals() *GlobalAssets
	Groups() *GroupAssets
	Labels() *LabelAssets
	Models() *ModelAssets
	Locations() *LocationAssets
	Resthooks() *ResthookAssets
	Templates() *TemplateAssets
	Topics() *TopicAssets
	Users() *UserAssets
}
