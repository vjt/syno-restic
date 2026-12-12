package api

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/runs"
)

func init() {
	handlers["runs.list"] = runsList
	handlers["plans.snapshots"] = plansSnapshots
}

type planParam struct {
	ID string `json:"id"`
}

// readPlanParam decodes {id} and checks it can name a plan: 400 otherwise, before any path is built from it.
func readPlanParam(params json.RawMessage) (string, error) {
	var p planParam
	if err := decode(params, &p); err != nil {
		return "", err
	}
	if !config.ValidPlanID(p.ID) {
		return "", &Error{Code: 400, Key: "id"}
	}
	return p.ID, nil
}

// runsList is a plan's run history from root's state dir, oldest first: the engine's own runs and those imported
// from Hyper Backup, as runs.List reads them. A plan with no history yet has none (a plan that no longer exists may
// still have one). A history the package may not read yet (the engine shares it after its next run) is 503
// runs_unreadable.
func runsList(_ context.Context, s *Server, params json.RawMessage) (any, error) {
	id, err := readPlanParam(params)
	if err != nil {
		return nil, err
	}
	if s.StateDir == "" {
		return map[string]any{"runs": []runs.Run{}}, nil
	}
	list, err := runs.List(s.StateDir, id)
	if errors.Is(err, runs.ErrUnreadable) {
		return nil, &Error{Code: 503, Key: "runs_unreadable"}
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"runs": list}, nil
}

// plansSnapshots counts a saved plan's snapshots in its repository, the ones its retention applies to (this NAS's,
// with the plan's tag), and names the latest: `restic snapshots` without a lock, with the plan's saved password and
// the package's copy of its destination. 404 for no such plan.
func plansSnapshots(ctx context.Context, s *Server, params json.RawMessage) (any, error) {
	id, err := readPlanParam(params)
	if err != nil {
		return nil, err
	}
	if s.Host == "" {
		return nil, errors.New("no host name")
	}
	b, err := s.loadPlan(id)
	if err != nil {
		return nil, err
	}
	dest, path := repoParts(b.Plan.Repository)
	if _, err := s.remote(dest); err != nil {
		return nil, err
	}
	ctx, cancel := s.deadline(ctx)
	defer cancel()
	list, err := s.restic(dest, path, b.Password).Snapshots(ctx, s.Host, "plan:"+id)
	if err != nil {
		return nil, resticError(ctx, err)
	}
	type snap struct {
		ID      string    `json:"id"`
		ShortID string    `json:"short_id"`
		Time    time.Time `json:"time"`
	}
	out := map[string]any{"count": len(list)}
	if len(list) > 0 {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Time.Before(list[j].Time) })
		last := list[len(list)-1]
		out["latest"] = snap{last.ID, last.ShortID, last.Time}
	}
	return out, nil
}
