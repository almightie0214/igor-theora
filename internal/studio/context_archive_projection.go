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

func replaceContextArchiveProjection(request *InvocationRequest, archives []ContextArchiveManifest) {
	stripContextArchiveProjection(request)
	if len(archives) == 0 {
		return
	}
	start := max(0, len(archives)-maxContextArchiveProjection)
	projection := contextArchiveProjection{Total: len(archives), Omitted: start, Items: make([]contextArchiveLocator, 0, len(archives)-start)}
	for _, archive := range archives[start:] {
		projection.Items = append(projection.Items, contextArchiveLocator{
			Source: archive.Source, Bytes: archive.Bytes, Digest: archive.Digest,
			Generation: archive.Generation, ItemStart: archive.ItemStart, ItemEnd: archive.ItemEnd,
		})
	}
	raw, err := json.Marshal(struct {
		Archives contextArchiveProjection `json:"context_archives"`
	}{projection})
	if err == nil {
		request.Content = append(request.Content, InvocationContent{ID: contextArchiveContentID, Kind: "text", Role: "user", Text: string(raw)})
	}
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
