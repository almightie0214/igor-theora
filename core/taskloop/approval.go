package taskloop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type approval struct {
	Destination                             string       `json:"destination"`
	Commits                                 string       `json:"commits,omitempty"`
	ID                                      string       `json:"id"`
	Stale                                   bool         `json:"stale"`
	Target                                  store.Target `json:"target"`
	Base, Candidate, Tree, Parent, Evidence string
	Parents                                 []string
	Verdict                                 roundVerdict
}

var errStale = lang.Errorf("기준이 바뀌어 승인이 무효입니다. 다시 실행해 검증하세요")
var errDestination = lang.Errorf("전송 주소가 변경되었습니다. 새 Task를 등록하세요")

func (r *run) needsReview() bool {
	v := r.verdicts[len(r.verdicts)-1]
	return r.candidateReview.ID != "" || r.task.policy.Landing == "review" || r.task.policy.Conflict == "review" && v.ConflictAccepted
}
func (r *run) invalidate() error {
	r.candidateReview.Stale = true
	r.candidateReview.ID = rand.Text()
	return errors.Join(errStale, r.opts.Store.SaveReview(r.task.ID, r.candidateReview))
}
func (r *run) preview(ctx context.Context, t targetBase) (approval, error) {
	var a approval
	oid, err := r.store.CommitExport(ctx, r.current, r.parent, "Theora: 검토")
	if err != nil {
		return a, err
	}
	tree, err := r.git.value(ctx, r.exportDir(), "rev-parse", oid+"^{tree}")
	if err != nil {
		return a, err
	}
	if err = r.verifyPatch(ctx, tree); err != nil {
		return a, err
	}
	v := r.verdicts[len(r.verdicts)-1]
	// Limits and supplemental rates are checked separately against current usage.
	spec := r.task
	spec.Controls = nil
	spec.prices = nil
	evidence := digest(jsonText(spec.StoredSpec()) + jsonText([]string{spec.policy.Landing, spec.policy.Conflict}) + jsonText(r.definition) + jsonText(v))
	var commits string
	if t.origin && r.needsReview() {
		commits, err = r.git.value(ctx, r.exportDir(), "log", "--format=%H %s", t.remote+".."+t.local)
		if err != nil {
			return a, err
		}
	}
	return approval{Destination: masked(t.address), Commits: commits, ID: rand.Text(), Target: t.binding(r.task.Base), Base: r.base, Candidate: r.current, Tree: tree, Parent: r.parent, Parents: r.heads.parents(), Verdict: v, Evidence: evidence}, nil
}

// Cross-format repositories have different object names for identical blobs.
// Full binary patches carry the bytes and mode changes in either format.
var indexHeader = regexp.MustCompile(`(?m)^index [a-f0-9]+\.\.[a-f0-9]+`)

func (r *run) verifyPatch(ctx context.Context, tree string) error {
	want, err := r.store.ExportPatch(ctx, r.base, r.current)
	if err != nil {
		return err
	}
	got, err := r.git.run(ctx, r.exportDir(), nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--binary", "--full-index", r.parent, tree, "--")
	if err != nil {
		return err
	}
	if len(tree) != 40 {
		got = indexHeader.ReplaceAll(got, nil)
		want = indexHeader.ReplaceAll(want, nil)
	}
	if !bytes.Equal(got, want) {
		return lang.Errorf("검토한 변경과 반영할 Git 변경이 다릅니다")
	}
	return nil
}

func (r *run) verifyCommit(ctx context.Context, a approval, oid string) error {
	actual, err := r.git.value(ctx, r.exportDir(), "show", "-s", "--format=%T %P", oid)
	if err != nil {
		return err
	}
	if actual != a.Tree+" "+strings.Join(a.Parents, " ") {
		return lang.Errorf("반영 커밋의 파일 트리 또는 부모가 검토한 결과와 다릅니다")
	}
	return nil
}

func (r *run) preflight(ctx context.Context, t targetBase) (bool, error) {
	a, err := r.preview(ctx, t)
	if err != nil {
		return false, err
	}
	held, err := r.git.value(ctx, r.exportDir(), "rev-parse", r.parent+"^{tree}")
	if err != nil {
		return false, err
	}
	if a.Tree == held {
		r.landing = store.Landing{Target: a.Target, Push: store.Unchanged}
		return false, r.landed(r.landing.Summary(), lang.Say("커밋하거나 push하지 않음"))
	}
	if r.needsReview() {
		if r.opts.Approval == "" {
			r.candidateReview = a
			return true, r.opts.Store.SaveReview(r.task.ID, a)
		}
		a.ID = r.opts.Approval
		// The target binds the branch and address. A local label is not approval evidence.
		if a.Target.AddressHash == "" {
			a.Destination = r.candidateReview.Destination
		}
		if jsonText(a) != jsonText(r.candidateReview) {
			return false, r.invalidate()
		}
	}
	if err = r.opts.Store.TaskStatus(r.task.ID, "landing"); err != nil {
		return false, err
	}
	return false, r.makeLanding(ctx, a)
}

func ReviewDiff(ctx context.Context, db *store.Store, id string) (result map[string]any, err error) {
	dir, data, err := db.ReviewData(id)
	if err != nil {
		return nil, err
	}
	r := run{dir: dir}
	if err = json.Unmarshal(data, &r.candidateReview); err != nil {
		return nil, err
	}
	if r.candidateReview.ID == "" {
		return nil, lang.Errorf("검토 후보가 없습니다")
	}
	r.git, err = isolatedGit(dir)
	if err != nil {
		return nil, err
	}
	return r.reviewPatches(ctx)
}

func Discard(db *store.Store, id, number string) (err error) {
	release, err := db.StartTask(id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	state, err := db.TaskRun(id)
	if err != nil {
		return err
	}
	var a approval
	if state == nil || state.Pending || state.Finished(id) != nil || number == "" || json.Unmarshal(state.Review, &a) != nil || a.ID != number {
		return lang.Errorf("폐기할 수 없습니다. 검토 번호와 반영 상태를 확인하세요")
	}
	if err = db.StopTask(id, "discarded", lang.Say("검토 후보를 폐기함"), ""); err != nil {
		return err
	}
	result := Result{Reason: "discarded", Dir: state.Dir, Round: a.Verdict.Round}
	if err = json.Unmarshal(state.Meter, &result.Meter); err != nil {
		return err
	}
	return errors.Join(cleanRunFiles(state.Dir), jsonFile(filepath.Join(state.Dir, "result.json"), result))
}

func checkApproval(state *store.TaskRun, number string) (approval, error) {
	var a approval
	if err := json.Unmarshal(state.Review, &a); err != nil {
		return a, err
	}
	if number != "" && (state.Pending || a.ID != number || a.Stale) {
		return a, lang.Errorf("승인할 수 없는 검토 번호입니다. 새로 고침하세요")
	}
	if number == "" && a.ID != "" && !a.Stale && !state.Pending {
		return a, lang.Errorf("검토 후보는 반영 또는 폐기를 선택하세요")
	}
	return a, nil
}

func (r *run) reviewPatches(ctx context.Context) (map[string]any, error) {
	a := r.candidateReview
	result := map[string]any{"review": a, "destination": a.Destination, "commits": a.Commits}
	var diffs []map[string]string
	for _, base := range append([]string{a.Parent}, a.Parents...) {
		if base == a.Parent && len(diffs) > 0 {
			continue
		}
		patch, e := r.git.run(ctx, r.exportDir(), nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--binary", "--full-index", base, a.Tree, "--")
		if e != nil {
			return nil, e
		}
		change := map[string]string{"base": base}
		if utf8.Valid(patch) {
			change["patch"] = string(patch)
		} else {
			change["patch_base64"] = base64.StdEncoding.EncodeToString(patch)
			change["warning"] = lang.Say("UTF-8로 읽을 수 없는 패치입니다. Base64 원본을 풀어 확인하세요.")
		}
		diffs = append(diffs, change)
	}
	result["diffs"] = diffs
	return result, nil
}
