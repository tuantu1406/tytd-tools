package xiyoujs

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"runtime"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// SimJob is one deterministic fight simulation job.
type SimJob struct {
	Role  json.RawMessage
	Stage int32
	Seed  int32
}

// EvalStats summarizes an offline multi-seed evaluation of a single loadout.
type EvalStats struct {
	Wins           int
	Tested         int
	WinRate        float64 // 0..100 (%)
	AvgHpLeftPct   float64 // 0..100 (%)
	MinHpLeftPct   float64 // 0..100 (%)
	AvgHpLeft      float64
	DeadCount      int
	FirstWinSeed   int32
	FirstWinResult *Result
}

type poolWorker struct {
	vm *goja.Runtime
	fn goja.Callable
}

var (
	poolMu      sync.Mutex
	poolCh      chan *poolWorker
	poolSize    int
	poolLastUse time.Time
	poolIdler   *time.Timer
)

// DefaultPoolWorkers returns a balanced worker count (up to 4 cores) to keep
// RAM modest while giving ~4x speedup on boss evaluation & loadout search.
func DefaultPoolWorkers() int {
	n := runtime.NumCPU()
	if n > 4 {
		n = 4
	}
	if n < 1 {
		n = 1
	}
	return n
}

func ensurePool(workers int) (chan *poolWorker, error) {
	if workers <= 0 {
		workers = DefaultPoolWorkers()
	}
	if workers > 6 {
		workers = 6
	}
	poolMu.Lock()
	defer poolMu.Unlock()
	if broken {
		return nil, ErrBroken
	}
	if poolIdler != nil {
		poolIdler.Stop()
	}
	poolLastUse = time.Now()
	if poolCh != nil && poolSize >= workers {
		return poolCh, nil
	}
	// Build missing workers up to requested size.
	if poolCh == nil {
		poolCh = make(chan *poolWorker, 6)
		poolSize = 0
	}
	need := workers - poolSize
	t0 := time.Now()
	for i := 0; i < need; i++ {
		r, fn, err := newVM()
		if err != nil {
			if poolSize == 0 {
				return nil, err
			}
			break
		}
		poolCh <- &poolWorker{vm: r, fn: fn}
		poolSize++
	}
	if need > 0 {
		log.Printf("[XiYou] sim pool đa nhân lên: %d worker goja (khởi tạo %v, tự giải phóng RAM sau %v)",
			poolSize, time.Since(t0).Round(time.Millisecond), idleRelease)
	}
	return poolCh, nil
}

func armPoolIdler() {
	poolMu.Lock()
	poolLastUse = time.Now()
	if poolIdler != nil {
		poolIdler.Stop()
	}
	poolIdler = time.AfterFunc(idleRelease, func() {
		poolMu.Lock()
		defer poolMu.Unlock()
		if poolCh != nil && time.Since(poolLastUse) >= idleRelease {
			for len(poolCh) > 0 {
				<-poolCh
			}
			poolCh = nil
			poolSize = 0
			log.Printf("[XiYou] sim pool đa nhân nghỉ (idle) — RAM trả về GC")
		}
	})
	poolMu.Unlock()
}

func runOnWorker(w *poolWorker, role json.RawMessage, stage, seed int32) (*Result, error) {
	watched := w.vm
	wd := time.AfterFunc(25*time.Second, func() { watched.Interrupt("sim pool watchdog") })
	v, err := callSafe(w.fn,
		w.vm.ToValue(string(role)), w.vm.ToValue(float64(stage)), w.vm.ToValue(float64(seed)), w.vm.ToValue(float64(45000)))
	wd.Stop()
	if err != nil {
		return nil, err
	}
	m, ok := v.Export().(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("sim output not an object")
	}
	if e, _ := m["error"].(string); e != "" {
		return &Result{ResultName: "ERR", Result: -1}, fmt.Errorf("sim: %s", e)
	}
	res := &Result{}
	if f, ok := m["result"].(int64); ok {
		res.Result = int(f)
	} else if f, ok := m["result"].(float64); ok {
		res.Result = int(f)
	}
	res.ResultName, _ = m["resultName"].(string)
	res.Ms = int(gi32(m["ms"]))
	res.Frames = int(gi32(m["frames"]))
	if f, ok := m["enemyHpLeft"].(float64); ok {
		res.EnemyHpLeft = f
	} else if f, ok := m["enemyHpLeft"].(int64); ok {
		res.EnemyHpLeft = float64(f)
	}
	if f, ok := m["enemyHpMax"].(float64); ok {
		res.EnemyHpMax = f
	} else if f, ok := m["enemyHpMax"].(int64); ok {
		res.EnemyHpMax = float64(f)
	}
	if lv, ok := m["levels"].([]interface{}); ok {
		for _, x := range lv {
			res.Levels = append(res.Levels, gi32(x))
		}
	}
	return res, nil
}

// SimBatch executes jobs in parallel across up to `workers` independent goja VMs.
// Results align 1:1 with jobs. If ctx is cancelled, remaining slots stay nil.
func SimBatch(ctx context.Context, jobs []SimJob, workers int) ([]*Result, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	if workers <= 0 {
		workers = DefaultPoolWorkers()
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	ch, err := ensurePool(workers)
	if err != nil {
		return nil, err
	}
	defer armPoolIdler()

	results := make([]*Result, len(jobs))
	var firstErr error
	var errMu sync.Mutex

	jobIdx := make(chan int, len(jobs))
	for i := range jobs {
		jobIdx <- i
	}
	close(jobIdx)

	var wg sync.WaitGroup
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobIdx {
				select {
				case <-ctx.Done():
					return
				default:
				}
				var w *poolWorker
				select {
				case <-ctx.Done():
					return
				case w = <-ch:
				}
				res, rerr := runOnWorker(w, jobs[idx].Role, jobs[idx].Stage, jobs[idx].Seed)
				if rerr != nil {
					// Rebuild wedged worker so pool stays healthy.
					if nr, nfn, berr := newVM(); berr == nil {
						ch <- &poolWorker{vm: nr, fn: nfn}
					} else {
						ch <- w
					}
					errMu.Lock()
					if firstErr == nil {
						firstErr = rerr
					}
					errMu.Unlock()
					continue
				}
				ch <- w
				results[idx] = res
			}
		}()
	}
	wg.Wait()
	return results, firstErr
}

// EvalLoadout runs a single role loadout across `seeds` in parallel and computes
// win rate plus average/min remaining boss HP percentage.
func EvalLoadout(ctx context.Context, role json.RawMessage, stage int32, seeds []int32, workers int) (EvalStats, error) {
	jobs := make([]SimJob, len(seeds))
	for i, s := range seeds {
		jobs[i] = SimJob{Role: role, Stage: stage, Seed: s}
	}
	results, err := SimBatch(ctx, jobs, workers)
	if err != nil && len(results) == 0 {
		return EvalStats{}, err
	}
	st := EvalStats{MinHpLeftPct: 100.0}
	var sumPct, sumHp float64
	for i, r := range results {
		if r == nil {
			continue
		}
		st.Tested++
		if r.Result == 2 {
			st.Wins++
			if st.FirstWinSeed == 0 {
				st.FirstWinSeed = seeds[i]
				st.FirstWinResult = r
			}
			st.MinHpLeftPct = 0
			continue
		}
		if r.Result == 1 {
			st.DeadCount++
		}
		sumHp += r.EnemyHpLeft
		pct := 100.0
		if r.EnemyHpMax > 0 {
			pct = (r.EnemyHpLeft / r.EnemyHpMax) * 100.0
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
		}
		sumPct += pct
		if pct < st.MinHpLeftPct {
			st.MinHpLeftPct = pct
		}
	}
	if st.Tested > 0 {
		st.WinRate = float64(st.Wins) * 100.0 / float64(st.Tested)
		st.AvgHpLeftPct = sumPct / float64(st.Tested)
		st.AvgHpLeft = sumHp / float64(st.Tested)
	}
	return st, err
}
