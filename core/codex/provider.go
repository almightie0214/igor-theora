package codex

// Provider is one registry row; cmd/theora pairs each ID with an Options constructor.
type Provider struct {
	ID, Name   string
	Login, Key bool
	KeyOnly    bool
	KeyHeader  string // Empty means Authorization: Bearer.
}

var Providers = []Provider{
	{ID: "codex", Name: "Codex", Login: true},
	{ID: "claude", Name: "Claude", Login: true, Key: true, KeyHeader: "x-api-key"},
	{ID: "xai", Name: "xAI", Login: true},
	{ID: "coral", Name: "Coral", Key: true, KeyOnly: true},
	{ID: "hive", Name: "Hive", Key: true, KeyOnly: true},
}

func ProviderByID(id string) (Provider, bool) {
	for _, provider := range Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}
