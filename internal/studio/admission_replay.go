package studio

import (
	"bytes"
	"encoding/json"
)

// Replay retains the original stored bytes/digest. Only absent optional budget
// fields introduced by T19 may be omitted from the incoming serialization, and
// only when their incoming value is unset. Every other byte must still match.
func admissionReplayMatches(old, current []byte, a AdmissionSnapshot) bool {
	if bytes.Equal(old, current) {
		return true
	}
	var legacy struct{ Budget map[string]json.RawMessage }
	if json.Unmarshal(old, &legacy) != nil {
		return false
	}
	budget, err := json.Marshal(a.Budget)
	if err != nil {
		return false
	}
	if _, present := legacy.Budget["Pricing"]; !present && a.Budget.Pricing == nil {
		budget = bytes.Replace(budget, []byte(`"Pricing":null,`), nil, 1)
	}
	if _, present := legacy.Budget["PreviousRun"]; !present && a.Budget.PreviousRun == "" {
		budget = bytes.Replace(budget, []byte(`"PreviousRun":"",`), nil, 1)
	}
	encoded, err := json.Marshal(struct {
		AdmissionSnapshot
		Budget json.RawMessage
	}{a, budget})
	return err == nil && bytes.Equal(old, encoded)
}
