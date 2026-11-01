package agent

import "encoding/json"

func RequestEvents(events []EventRecord) ([]EventRecord, error) {
	requests, err := AssembleRequests(events)
	if err != nil {
		return nil, err
	}
	events = append([]EventRecord(nil), events...)
	index := 0
	for i, event := range events {
		if event.Kind != ModelRequest {
			continue
		}
		var snapshot struct{ Items json.RawMessage }
		json.Unmarshal([]byte(event.Payload), &snapshot)
		if snapshot.Items == nil {
			payload, err := json.Marshal(requests[index])
			if err != nil {
				return nil, err
			}
			events[i].Payload = string(payload)
		}
		index++
	}
	return events, nil
}
