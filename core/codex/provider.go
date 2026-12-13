package codex

type Provider struct {
	ID, Name       string
	Key            bool
	ServiceAccount bool
	KeyOnly        bool
	JudgeOnly      bool
	Models         []string // Fixed catalog for a provider without a discovery endpoint.
	KeyHeader      string   // Empty means Authorization: Bearer.
	PDF            bool     // The provider's request format carries a PDF whole.
}

var Providers = []Provider{
	{ID: "codex", Name: "Codex", Key: true, PDF: true},
	{ID: "claude", Name: "Claude", Key: true, KeyHeader: "x-api-key", PDF: true},
	{ID: "xai", Name: "xAI"},
	{ID: "coral", Name: "Coral", Key: true, KeyOnly: true},
	{ID: "hive", Name: "Hive", Key: true, KeyOnly: true},
	{ID: "tokenharbor", Name: "Token Harbor", Key: true, KeyOnly: true},
	{ID: "vertex", Name: "Vertex AI", Key: true, KeyOnly: true, ServiceAccount: true, PDF: true},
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

// ReadsPDF reports whether a PDF attached to a message reaches the provider's model
// whole. The others receive a notice in its place.
func ReadsPDF(id string) bool {
	provider, _ := ProviderByID(id)
	return provider.PDF
}
