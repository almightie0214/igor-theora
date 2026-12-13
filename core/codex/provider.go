package codex

type Provider struct {
	ID, Name       string
	Key            bool
	ServiceAccount bool
	KeyOnly        bool
	JudgeOnly      bool
	Models         []string // Fixed catalog for a provider without a discovery endpoint.
	KeyHeader      string   // Empty means Authorization: Bearer.
}

var Providers = []Provider{
	{ID: "codex", Name: "Codex", Key: true},
	{ID: "claude", Name: "Claude", Key: true, KeyHeader: "x-api-key"},
	{ID: "xai", Name: "xAI"},
	{ID: "coral", Name: "Coral", Key: true, KeyOnly: true},
	{ID: "hive", Name: "Hive", Key: true, KeyOnly: true},
	{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true},
	{ID: "vertex", Name: "Vertex AI", Key: true, KeyOnly: true, ServiceAccount: true},
	{ID: "typesafe", Name: "TypeSafe (Jev)", Key: true, KeyOnly: true, JudgeOnly: true, Models: []string{"jev-preview", "jev-latest"}},
	{ID: "google", Name: "Google (Gemini decision)", Key: true, KeyOnly: true, JudgeOnly: true, Models: []string{"gemini-decision-1"}, KeyHeader: "x-goog-api-key"},
}

func ProviderByID(id string) (Provider, bool) {
	for _, provider := range Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}
