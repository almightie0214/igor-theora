package theora

import (
	"context"
	"net/http"
	"strconv"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// scheduleRoutes serve what runs by itself at set times.
func (a *consoleAPI) scheduleRoutes(mux *http.ServeMux) {
	one := func(do func(r *http.Request, id int64) (any, error)) endpoint {
		return func(r *http.Request) (any, error) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil {
				return nil, &apiError{400, err}
			}
			result, err := do(r, id)
			return result, clientError(err)
		}
	}
	for route, fn := range map[string]endpoint{
		"GET /api/schedules": func(r *http.Request) (any, error) {
			ids, err := a.db.MissingRunUsage()
			if err != nil {
				return nil, err
			}
			failures, err := a.indexUsage(r.Context(), ids)
			if err != nil {
				return nil, err
			}
			list, err := a.conversations.Schedules()
			for _, s := range list {
				for i := range s.Runs {
					s.Runs[i].UsageError = failures[s.Runs[i].Item]
				}
			}
			return list, err
		},
		"POST /api/schedules": func(r *http.Request) (any, error) {
			return a.saveSchedule(r, 0)
		},
		"PUT /api/schedules/{id}": one(a.saveSchedule),
		"DELETE /api/schedules/{id}": one(func(_ *http.Request, id int64) (any, error) {
			return okResult(a.conversations.DeleteSchedule(id, false))
		}),
		"POST /api/schedules/{id}/restore": one(func(_ *http.Request, id int64) (any, error) {
			return okResult(a.conversations.DeleteSchedule(id, true))
		}),
		"PUT /api/schedules/{id}/paused": one(func(r *http.Request, id int64) (any, error) {
			var b struct{ Paused bool }
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			return okResult(a.conversations.PauseSchedule(id, b.Paused))
		}),
		"POST /api/schedules/{id}/run": one(func(_ *http.Request, id int64) (any, error) {
			item, err := a.conversations.RunSchedule(id)
			return map[string]string{"item": item}, err
		}),
		"POST /api/schedules/next": func(r *http.Request) (any, error) {
			var every store.Every
			if err := decode(r, &every, 1<<10); err != nil {
				return nil, err
			}
			next, err := a.conversations.NextTurn(every)
			return map[string]string{"next": next}, clientError(err)
		},
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) saveSchedule(r *http.Request, id int64) (any, error) {
	var s store.Schedule
	if err := decode(r, &s, 1<<20); err != nil {
		return nil, err
	}
	if s.Model.Model != "" { // Those of Tasks have none.
		if err := a.checkChatModel(r.Context(), &s.Model); err != nil {
			return nil, err
		}
	}
	s.ID, s.Kind = id, "ask" // The assistant makes those of Tasks.
	id, err := a.conversations.SaveSchedule(r.Context(), s)
	return map[string]int64{"id": id}, clientError(err)
}

func (a *consoleAPI) schedulesChanged() { a.publish("event: schedules\ndata: {}\n\n") }

// runFailed tells the person that a schedule could not even begin its turn, for no conversation does.
func (a *consoleAPI) runFailed(s store.Schedule, why string) {
	n, phones := a.announce(Notice{ID: "schedule-" + strconv.FormatInt(s.ID, 10), Path: "/now/schedules", Title: lang.Say("예약 실패 · %s", s.Name), Body: why, news: true}, false)
	if phones {
		a.wg.Go(func() { a.push(n) })
	}
}

// nothingToTell puts the conversation of a turn away at its end. One that something else is open in, or that the person left
// something in, stays.
func (a *consoleAPI) nothingToTell(id string) {
	a.attend(id)
	if err := a.putAway(a.ctx, id); err != nil && !stays(err) && a.ctx.Err() == nil {
		a.output.report(lang.Errorf("%s: 볼 것이 없는 예약의 대화를 보관하지 못함", id), err)
	}
	a.settingsChanged()
	a.schedulesChanged()
}

func (a *consoleAPI) putAway(ctx context.Context, id string) error {
	defer a.lockItem(id)()
	item, err := a.db.ArchiveItem(id)
	if err != nil {
		return err
	}
	if _, err := a.archiveItem(ctx, item, true); err != nil {
		return err
	}
	a.packLater(id)
	return a.db.RunArchived(id)
}

// sweepRuns forgets the turns that no list shows any more, with the conversations that were put away at their end.
func (a *consoleAPI) sweepRuns(ctx context.Context) error {
	old, err := a.db.OldRuns()
	if err != nil {
		return err
	}
	for _, run := range old {
		if run.Archived != "" {
			item, err := a.db.ArchiveItem(run.Archived)
			if err == nil {
				err = a.deleteArchive(ctx, item)
			}
			if err != nil { // The turn stays, for it alone tells of the archive.
				return err
			}
		}
		if err := a.db.DropRun(run.ID); err != nil {
			return err
		}
	}
	return a.db.DropSchedules()
}
