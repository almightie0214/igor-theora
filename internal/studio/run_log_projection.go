package studio

import "encoding/json"

// Stored rows are immutable evidence, including rows produced when a later tool
// was incorrectly treated as proof that preceding text was public. Project at
// serialization, after row/digest validation, so replay accounting and command
// identity continue to use the exact original bytes. Every API delivery of a
// batch (snapshot, live subscription and catch-up) crosses this same boundary.
func (batch RunLogBatch) MarshalJSON() ([]byte, error) {
	type publicBatch RunLogBatch
	out := publicBatch(batch)
	out.Observations = PublicRunLogObservations(batch.Observations)
	return json.Marshal(out)
}

// PublicRunLogObservations is also used by Bridge's smaller wire batch.
func PublicRunLogObservations(observations []RunLogPublicObservation) []RunLogPublicObservation {
	out := make([]RunLogPublicObservation, len(observations))
	for i, observation := range observations {
		if observation.Kind != "text_append" || observation.TextSource != "assistant_commentary" {
			observation.Text = ""
		}
		observation.Text = publicDisplayText(observation.Text)
		observation.Name = publicDisplayText(observation.Name)
		observation.Status = publicDisplayText(observation.Status)
		observation.Category = publicDisplayText(observation.Category)
		observation.Action = publicDisplayText(observation.Action)
		observation.Subject = publicDisplayText(observation.Subject)
		observation.Summary = publicDisplayText(observation.Summary)
		out[i] = observation
	}
	return out
}
