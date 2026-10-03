package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localAuthoringEdit struct {
	Project          flow.ProjectKey
	Case             string
	Command          string
	ExpectedRevision uint64
	Source           studio.AuthoringSource
	Input            string
	Draft            studio.AuthoringDraft
	ReviewedTaskKeys []string
	CallID           string
}

type localAuthoringQuery struct {
	Project       flow.ProjectKey
	Case          string
	Revision      uint64
	Digest        [32]byte
	Decision      string
	CommandDigest [32]byte
}

type authoringPreparationResult struct {
	Preparation                 *studio.AuthoringPreparation `json:",omitempty"`
	Approved                    bool
	Errors                      []AuthoringFieldError
	Receipt                     *flow.PublishReceipt `json:",omitempty"`
	RecoveringPriorRegistration bool                 `json:",omitempty"`
}

func (h *LocalAPI) authoringCaseRoutes(owner flow.Root, store *studio.Store) {
	h.routes["/api/authoring/case/projection"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) { return h.authoringProjection(ctx, owner, c) })}
	h.routes["/api/authoring/case/save"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localAuthoringEdit) (any, error) {
		c.Source.Digest = sha256.Sum256([]byte(c.Input))
		return store.SaveAuthoringDraft(ctx, studio.AuthoringEdit{Project: string(c.Project), Case: c.Case, Principal: h.config.Principal,
			Command: c.Command, ExpectedRevision: c.ExpectedRevision, Source: c.Source, Input: c.Input, Draft: c.Draft, ReviewedTaskKeys: c.ReviewedTaskKeys, CallID: c.CallID})
	})}
	h.routes["/api/authoring/case/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localAuthoringQuery) (any, error) {
		return store.QueryAuthoringDraft(ctx, string(c.Project), c.Case, h.config.Principal, c.Revision)
	})}
	h.routes["/api/authoring/case/prepare"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localAuthoringQuery) (any, error) {
		return h.prepareAuthoringCase(ctx, store, c)
	})}
	h.routes["/api/authoring/case/approve"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localAuthoringQuery) (any, error) {
		preparation, _, err := store.QueryAuthoringPreparation(ctx, string(c.Project), c.Case, h.config.Principal, c.Decision)
		if err != nil {
			return nil, err
		}
		if !h.authoringAuthorityCurrent(preparation) {
			return nil, studio.ErrConflict
		}
		err = store.ApproveAuthoring(ctx, studio.AuthoringApproval{Project: string(c.Project), Case: c.Case, Principal: h.config.Principal, Decision: c.Decision, CommandDigest: c.CommandDigest})
		return authoringPreparationResult{Preparation: &preparation, Approved: err == nil}, err
	})}
	h.routes["/api/authoring/case/receipt"] = localRoute{execute: localCommand(func(ctx context.Context, c localAuthoringQuery) (any, error) {
		return h.authoringCaseReceipt(ctx, owner, store, c, false)
	})}
	h.routes["/api/authoring/case/publish"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localAuthoringQuery) (any, error) {
		return h.authoringCaseReceipt(ctx, owner, store, c, true)
	})}
}

func (h *LocalAPI) authoringTarget() string {
	if h.config.Development == nil {
		return ""
	}
	return h.config.Development.IntegrationGitTarget.RepositoryRefKey
}

func (h *LocalAPI) authoringAuthorityCurrent(p studio.AuthoringPreparation) bool {
	return p.Request.Authority == h.config.AuthorityRevision && p.Request.Target == h.authoringTarget()
}

func (h *LocalAPI) prepareAuthoringCase(ctx context.Context, store *studio.Store, c localAuthoringQuery) (authoringPreparationResult, error) {
	var fields []AuthoringFieldError
	invalid := errors.New("invalid authoring candidate")
	request := studio.AuthoringPrepare{Project: string(c.Project), Case: c.Case, Revision: c.Revision, Digest: c.Digest,
		Principal: h.config.Principal, Target: h.authoringTarget(), Authority: h.config.AuthorityRevision, Compiler: "development", Template: "development"}
	// Fingerprint the actual compiler result with fixed reserved identities.
	// A compiler/template change cannot reuse a different candidate's preparation.
	revision, err := store.QueryAuthoringDraft(ctx, request.Project, request.Case, request.Principal, request.Revision)
	if err != nil {
		return authoringPreparationResult{}, err
	}
	probe, failures := compileAuthoringRevision(revision, strings.Repeat("0", 64), "compiler-fingerprint", request.Target, request.Authority)
	if len(failures) != 0 {
		return authoringPreparationResult{Errors: failures}, nil
	}
	probeBytes, err := json.Marshal(probe)
	if err != nil {
		return authoringPreparationResult{}, err
	}
	compiler := sha256.Sum256(probeBytes)
	template := sha256.Sum256([]byte(developmentTaskContentTemplate))
	request.Compiler, request.Template = hex.EncodeToString(compiler[:]), hex.EncodeToString(template[:])
	prepared, err := store.PrepareAuthoring(ctx, request, func(revision studio.AuthoringRevision, key, decision string) (json.RawMessage, error) {
		command, failures := compileAuthoringRevision(revision, key, decision, request.Target, request.Authority)
		fields = failures
		if len(fields) != 0 {
			return nil, invalid
		}
		return json.Marshal(command)
	})
	if errors.Is(err, invalid) {
		return authoringPreparationResult{Errors: fields}, nil
	}
	if err != nil {
		return authoringPreparationResult{}, err
	}
	return authoringPreparationResult{Preparation: &prepared}, nil
}

func (h *LocalAPI) authoringCaseReceipt(ctx context.Context, owner flow.Root, store *studio.Store, c localAuthoringQuery, publish bool) (authoringPreparationResult, error) {
	prepared, approved, err := store.QueryAuthoringPreparation(ctx, string(c.Project), c.Case, h.config.Principal, c.Decision)
	if err != nil {
		return authoringPreparationResult{}, err
	}
	out := authoringPreparationResult{Preparation: &prepared, Approved: approved}
	var command flow.PublishCommand
	if err := json.Unmarshal(prepared.Command, &command); err != nil {
		return out, err
	}
	receipt, found, err := owner.QueryPublishReceipt(ctx, command)
	if err != nil {
		return out, err
	}
	if found {
		out.Receipt = &receipt
		return out, nil
	}
	if !publish {
		return out, nil
	}
	return h.publishAuthoringCase(ctx, owner, store, c, out, command)
}

func (h *LocalAPI) publishAuthoringCase(ctx context.Context, owner flow.Root, store *studio.Store, c localAuthoringQuery, out authoringPreparationResult, command flow.PublishCommand) (authoringPreparationResult, error) {
	prepared := out.Preparation
	if !out.Approved || !h.authoringAuthorityCurrent(*prepared) || c.CommandDigest != prepared.CommandDigest {
		return out, studio.ErrConflict
	}
	registration, err := store.BeginAuthoringRegistration(ctx, studio.AuthoringApproval{Project: string(c.Project), Case: c.Case, Principal: h.config.Principal, Decision: c.Decision, CommandDigest: c.CommandDigest}, h.authoringTarget(), h.config.AuthorityRevision)
	if err != nil {
		return out, err
	}
	if registration.Decision != prepared.Decision {
		previous := c
		previous.Decision = registration.Decision
		recovery, err := h.authoringCaseReceipt(ctx, owner, store, previous, false)
		recovery.RecoveringPriorRegistration = true
		return recovery, err
	}
	receipt, err := owner.Publish(ctx, command)
	if err == nil {
		out.Receipt = &receipt
	}
	return out, err
}
