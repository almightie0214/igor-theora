package theora

import (
	"math/big"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (a *consoleAPI) usageRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/usage":           a.usageReport,
		"PUT /api/settings/prices": a.savePrice,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// worth is what calls paid by the token cost at the prices written down now, and the calls left out of it.
type worth struct {
	USD float64 `json:"usd"`
	// Unpriced calls have no price, and of the uncounted ones the provider did not tell the tokens.
	Unpriced  int64 `json:"unpriced,omitzero"`
	Uncounted int64 `json:"uncounted,omitzero"`
	cost      *big.Rat
}

// add counts calls in, unless they are not paid by the token.
func (w *worth) add(prices config.Prices, c store.ModelCalls) {
	if !provider.Payable(c.Provider) {
		return
	}
	price, priced := prices[c.Provider+"/"+c.Model]
	counts, cache := provider.Countable(c.Provider, c.Usage, price)
	switch u := c.Usage; {
	case !priced:
		w.Unpriced += c.Calls
	case !counts || !cache:
		w.Uncounted += c.Calls
	default:
		if w.cost == nil {
			w.cost = new(big.Rat)
		}
		w.cost.Add(w.cost, price.Cost(u.Input-u.CachedInput-u.CacheWrite, u.CachedInput, u.CacheWrite, u.Output))
		w.USD, _ = w.cost.Float64()
	}
}

type pricedRow struct {
	store.UsageRow
	Worth *worth `json:"worth,omitempty"`
	// Payable marks a model that a price can be written down for, and Price is that price.
	Payable bool          `json:"payable,omitzero"`
	Price   *config.Price `json:"price,omitempty"`
}

type pricedReport struct {
	Rows  []pricedRow       `json:"rows"`
	Total store.UsageTotals `json:"total"`
	// Worth is there once any price is.
	Worth         *worth            `json:"worth,omitempty"`
	WrongPrices   map[string]string `json:"wrong_prices,omitempty"`
	ArchiveErrors map[string]string `json:"archive_errors,omitempty"`
}

func (a *consoleAPI) usageReport(r *http.Request) (any, error) {
	query := r.URL.Query()
	scope := store.UsageScope{Project: query.Get("project"), By: query.Get("by")}
	for name, at := range map[string]*time.Time{"since": &scope.Since, "until": &scope.Until} {
		if value := query.Get(name); value != "" {
			var err error
			if *at, err = time.Parse(time.RFC3339, value); err != nil {
				return nil, &apiError{400, lang.Errorf("%s에 RFC3339 시각이 필요합니다", name)}
			}
		}
	}
	if !scope.ValidGroup() {
		return nil, &apiError{400, lang.Errorf("by에 provider·model·account·role·owner·date 중 하나가 필요합니다")}
	}
	ids, err := a.db.MissingUsage(scope)
	if err != nil {
		return nil, err
	}
	failures, err := a.indexUsage(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	prices, wrong, err := config.ReadPrices(a.home)
	if err != nil {
		return nil, err
	}
	report, err := a.db.UsageReport(scope, len(prices) > 0)
	if err != nil {
		return nil, err
	}
	priced := pricedReport{Rows: []pricedRow{}, Total: report.Total, WrongPrices: map[string]string{}, ArchiveErrors: failures}
	for name, err := range wrong {
		priced.WrongPrices[name] = a.language().Error(err)
	}
	for _, row := range report.Rows {
		p := pricedRow{UsageRow: row, Payable: scope.By == "model" && provider.Payable(row.Provider)}
		if price, ok := prices[row.Provider+"/"+row.Key]; ok && p.Payable {
			p.Price = &price
		}
		priced.Rows = append(priced.Rows, p)
	}
	if len(prices) > 0 {
		priced.addWorth(prices, report.Calls)
	}
	return priced, nil
}

func (report *pricedReport) addWorth(prices config.Prices, calls []store.ModelCalls) {
	type group struct{ key, provider, kind string }
	of := map[group]*worth{}
	report.Worth = &worth{}
	for _, c := range calls {
		g := group{c.Key, c.Group, c.Kind}
		if of[g] == nil {
			of[g] = &worth{}
		}
		of[g].add(prices, c)
		report.Worth.add(prices, c)
	}
	for i, row := range report.Rows {
		if w := of[group{row.Key, row.Provider, row.Kind}]; w != nil && *w != (worth{}) {
			report.Rows[i].Worth = w
		}
	}
}

// contextParts is what fills the model's context, with what the conversation has cost.
func (a *consoleAPI) contextParts(r *http.Request) (any, error) {
	id := r.PathValue("id")
	parts, err := a.conversations.ContextParts(r.Context(), id)
	if err != nil {
		return nil, err
	}
	answer := struct {
		session.Transcript
		Worth *worth `json:"worth,omitempty"`
		// Reread is what the next word costs when the provider has forgotten all of it.
		Reread float64 `json:"reread_usd,omitzero"`
	}{Transcript: parts}
	prices, _, err := config.ReadPrices(a.home)
	if err != nil || len(prices) == 0 {
		return answer, nil // theora.json that cannot be read has a line of its own among the settings.
	}
	calls, err := a.db.ConversationCalls(id)
	if err != nil {
		return nil, err
	}
	answer.Worth = &worth{}
	for _, c := range calls {
		answer.Worth.add(prices, c)
	}
	c, err := a.db.Conversation(id)
	if err != nil {
		return nil, err
	}
	size, err := a.conversations.Context(id)
	if err != nil {
		return nil, err
	}
	if price, ok := prices[c.Model.Provider+"/"+c.Model.Model]; ok && size != nil && provider.Payable(c.Model.Provider) {
		answer.Reread, _ = provider.Reread(c.Model.Provider, size.Tokens, price).Float64()
	}
	return answer, nil
}

func (a *consoleAPI) savePrice(r *http.Request) (any, error) {
	var body struct {
		config.ModelName
		Price *config.Price `json:"price"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	if body.Price != nil {
		body.Price.Date = time.Now().Format(time.DateOnly)
	}
	return okResult(a.changePrice(body.Provider+"/"+body.Model, func(price **config.Price) error {
		*price = body.Price
		return nil
	}))
}

// changePrice shows change the price of a model, nil for one with none that can be read.
func (a *consoleAPI) changePrice(name string, change func(**config.Price) error) error {
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	saved, _, err := config.ReadPrices(a.home)
	if err != nil {
		return err
	}
	var price *config.Price
	if p, ok := saved[name]; ok {
		price = &p
	}
	if err := change(&price); err != nil {
		return err
	}
	defer a.settingsChanged()
	return config.SavePrice(a.home, name, price)
}
