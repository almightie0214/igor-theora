package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDesignQueueWriteRoutes() []consoleRoute {
	action := func(c *consoleControl, ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
		return c.designQueue(ctx, path, data, target.Store, target)
	}
	var routes []consoleRoute
	for _, path := range []string{"/design/queue/cancel", "/design/queue/edit", "/design/queue/hold", "/design/queue/now"} {
		body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
		if path == "/design/queue/edit" {
			body.limit = 16 * 1024 * 1024
		}
		routes = append(routes, consolePostRoute(path, true, true, body, action))
	}
	return routes
}

type designInput struct {
	Chat           int64           `json:"chat"`
	Text           string          `json:"text"`
	Model          json.RawMessage `json:"model"`
	Mode           string          `json:"mode"`
	RequestID      string          `json:"request_id"`
	AcceptsChoices bool            `json:"accepts_choices"`
	Attachments    []struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
		Data []byte `json:"data"`
	} `json:"attachments"`
}

func designSendInput(data []byte) (int64, store.DesignTurnInput, error) {
	var in struct {
		designInput
		Chat json.RawMessage `json:"chat"`
		Goal json.RawMessage `json:"goal"`
	}
	var goal string
	if err := decodeConsole(data, &in); err != nil {
		return 0, store.DesignTurnInput{}, err
	}
	if in.Goal != nil {
		if in.Chat != nil {
			return 0, store.DesignTurnInput{}, errors.New(lang.Text(lang.Current(), "대화와 Goal을 함께 지정할 수 없습니다"))
		}
		if err := json.Unmarshal(in.Goal, &goal); err != nil || strings.TrimSpace(goal) == "" {
			return 0, store.DesignTurnInput{}, errors.New(lang.Text(lang.Current(), "Goal id는 비어 있지 않은 문자열이어야 합니다"))
		}
	}
	if in.Chat != nil {
		if err := json.Unmarshal(in.Chat, &in.designInput.Chat); err != nil {
			return 0, store.DesignTurnInput{}, err
		}
	}
	input, err := in.turnInput(false)
	input.GoalID = goal
	return in.designInput.Chat, input, err
}

func (in designInput) turnInput(answer bool) (store.DesignTurnInput, error) {
	language := lang.Current()
	input := store.DesignTurnInput{Text: in.Text, Mode: in.Mode, RequestID: in.RequestID, RequestedModel: in.Model, AcceptsChoices: in.AcceptsChoices}
	for _, a := range in.Attachments {
		input.Attachments = append(input.Attachments, store.DesignAttachment{Name: a.Name, Mime: a.Mime, Data: a.Data})
	}
	if in.Chat < 0 || len(in.Text) > 32768 || (!answer && strings.TrimSpace(in.Text) == "" && len(in.Attachments) == 0) {
		return input, errors.New(lang.Text(language, "메시지는 text 또는 첨부가 있어야 하며 text는 32 KiB 이하입니다"))
	}
	if !slices.Contains([]string{"", "send", "queue", "steer"}, in.Mode) {
		return input, errors.New(lang.Text(language, "mode는 queue 또는 steer여야 합니다"))
	}
	if (in.Mode == "queue" || in.Mode == "steer" || answer) && strings.TrimSpace(in.RequestID) == "" {
		return input, errors.New(lang.Text(language, "request_id가 필요합니다"))
	}
	switch strings.SplitAfterN(in.RequestID, ":", 2)[0] {
	case "handover:", "forward:", "newchat:", "carried:":
		return input, errors.New(lang.Text(language, "예약된 request_id 접두는 사용할 수 없습니다"))
	}
	return input, nil
}

func (c *consoleControl) designDeliveryResult(ctx context.Context, s *store.Store, chat int64, d store.DesignDelivery, err error, target consoleTarget) (consoleRow, int, error) {
	if err != nil {
		return designWriteError(ctx, s, chat, err)
	}
	stopping, err := designStopping(ctx, s, []store.DesignTurn{d.DesignTurn})
	if err != nil {
		return nil, 500, err
	}
	row, err := designTurnRow(d.DesignTurn, stopping[d.RunID])
	if err != nil {
		return nil, 500, err
	}
	designDeliveryFields(row, d)
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": d.ChatID, "turn": d.ID, "input": row}, 200, nil
}

func designDeliveryFields(row consoleRow, d store.DesignDelivery) {
	row["delivery"], row["edit_version"], row["request_id"] = d.Delivery, d.EditVersion, d.RequestID
	row["previous_turn_id"], row["source_turn_id"] = d.PreviousTurnID, d.SourceTurnID
}

func (c *consoleControl) designQueue(ctx context.Context, path string, data []byte, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var in struct {
		designInput
		Turn    int64  `json:"turn"`
		Version *int64 `json:"edit_version"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	if in.Chat <= 0 || in.Turn <= 0 || in.Version == nil || *in.Version < 0 {
		return nil, 400, errors.New(lang.Text(language, "chat, turn, edit_version을 확인하세요"))
	}
	var d store.DesignDelivery
	var err error
	switch path {
	case "/design/queue/edit":
		var input store.DesignTurnInput
		input, err = in.turnInput(false)
		if err != nil {
			return nil, 400, err
		}
		var code int
		input.Model, code, err = c.designInputModel(ctx, in.Model, s, in.Chat)
		if err != nil {
			return nil, code, err
		}
		d, err = s.EditDesignQueue(ctx, in.Chat, in.Turn, *in.Version, input, c.now())
	case "/design/queue/cancel":
		d, err = s.CancelDesignQueue(ctx, in.Chat, in.Turn, *in.Version, c.now())
	case "/design/queue/hold":
		d, err = s.HoldDesignQueue(ctx, in.Chat, in.Turn, *in.Version, c.now())
	case "/design/queue/now":
		d, err = s.PromoteDesignQueue(ctx, in.Chat, in.Turn, *in.Version, c.now())
	}
	return c.designDeliveryResult(ctx, s, in.Chat, d, err, target)
}

func checkDesignModel(role config.Role, roles map[string][]config.Role, models config.Models) error {
	language := lang.Current()
	savedEffort, savedTier := false, false
	for _, r := range consoleRoleEntries(roles) {
		if r.Provider == role.Provider && r.Model == role.Model {
			savedEffort = savedEffort || r.Effort == role.Effort
			savedTier = savedTier || r.ServiceTier == role.ServiceTier
		}
	}
	caps := models.Capabilities[role.Provider+":"+role.Model]
	levels := caps.ReasoningEfforts
	outOfList := levels != nil && !containsAccount(levels, role.Effort)
	if role.Effort == "" || !savedEffort && outOfList && !cliEffortUnsupported(role.Provider, levels) {
		return errors.New(lang.Text(language, "모델 provider와 effort를 확인하세요"))
	}
	return checkDesignTier(role, caps.ServiceTiers, savedTier)
}

func cliEffortUnsupported(provider string, levels []string) bool {
	return levels != nil && len(levels) == 0 && slices.Contains(config.CLIProviders, provider)
}

func checkDesignTier(role config.Role, tiers []config.ModelServiceTier, saved bool) error {
	language := lang.Current()
	if role.ServiceTier == "" || role.ServiceTier == "default" {
		return nil
	}
	if role.Provider != "codex" {
		return errors.New(lang.Text(language, "service_tier는 codex provider에만 쓴다"))
	}
	if saved || tiers == nil {
		return nil
	}
	for _, tier := range tiers {
		if tier.ID == role.ServiceTier {
			return nil
		}
	}
	return errors.New(lang.Text(language, "이 모델에서 확인되지 않은 service_tier입니다"))
}
