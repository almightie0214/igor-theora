package codex

type Provider struct {
	ID, Name       string
	Key            bool
	ServiceAccount bool
	KeyOnly        bool
	KeyHeader      string // Empty means Authorization: Bearer.
}

var Providers = []Provider{
	{ID: "codex", Name: "Codex", Key: true},
	{ID: "claude", Name: "Claude", Key: true, KeyHeader: "x-api-key"},
	{ID: "xai", Name: "xAI"},
	{ID: "coral", Name: "Coral", Key: true, KeyOnly: true},
	{ID: "hive", Name: "Hive", Key: true, KeyOnly: true},
	{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true},
	{ID: "vertex", Name: "Vertex AI", Key: true, KeyOnly: true, ServiceAccount: true},
}

func ProviderByID(id string) (Provider, bool) {
	for _, provider := range Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}
