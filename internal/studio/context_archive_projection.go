package studio

import (
	"encoding/json"
	"slices"
)

const (
	contextArchiveContentID     = "dynamic-context-archives"
	maxContextArchiveProjection = 16
)

type contextArchiveLocator struct {
	Source     string
	Bytes      int
	Digest     [32]byte
	Generation uint64
	ItemStart  int
	ItemEnd    int
}

type contextArchiveProjection struct {
	Total   int
	Omitted int `json:",omitzero"`
	Items   []contextArchiveLocator
}

func appendContextArchiveProjection(request *InvocationRequest, archive ContextArchiveManifest) {
	projection := decodeContextArchiveProjection(*request)
	projection.Total = int(archive.Generation)
	projection.Items = append(projection.Items, contextArchiveLocator{
		Source: archive.Source, Bytes: archive.Bytes, Digest: archive.Digest,
		Generation: archive.Generation, ItemStart: archive.ItemStart, ItemEnd: archive.ItemEnd,
	})
	if len(projection.Items) > maxContextArchiveProjection {
		projection.Items = slices.Clone(projection.Items[len(projection.Items)-maxContextArchiveProjection:])
	}
	projection.Omitted = projection.Total - len(projection.Items)
	stripContextArchiveProjection(request)
	raw, err := json.Marshal(struct {
		Archives contextArchiveProjection `json:"context_archives"`
	}{projection})
	if err == nil {
		request.Content = append(request.Content, InvocationContent{ID: contextArchiveContentID, Kind: "text", Role: "user", Text: string(raw)})
	}
}

func decodeContextArchiveProjection(request InvocationRequest) contextArchiveProjection {
	item := archiveProjectionItem(request)
	if item == nil {
		return contextArchiveProjection{}
	}
	var envelope struct {
		Archives contextArchiveProjection `json:"context_archives"`
	}
	if json.Unmarshal([]byte(item.Text), &envelope) != nil {
		return contextArchiveProjection{}
	}
	return envelope.Archives
}

func stripContextArchiveProjection(request *InvocationRequest) {
	request.Content = slices.DeleteFunc(request.Content, func(item InvocationContent) bool { return item.ID == contextArchiveContentID })
}

func archiveProjectionItem(request InvocationRequest) *InvocationContent {
	for i := range request.Content {
		if request.Content[i].ID == contextArchiveContentID {
			return &request.Content[i]
		}
	}
	return nil
}
