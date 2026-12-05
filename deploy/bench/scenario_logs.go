package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	logChunkBytes       = 32 << 10
	logOverrun          = 2
	logChunkSlack       = 64 << 10
	logJobWait          = 5 * time.Minute
	logPollEvery        = time.Second
	logPageLimit        = 500
	logSampledJobs      = 6
	logRetryFallback    = time.Second
	logDownloadPause    = 200 * time.Millisecond
	logRunnerCapacity   = 64
	logSeedName         = "log-seed"
	logTruncatedAtLeast = 2
)

func writeLoadRecording(path string, maxBytes int) error {
	text := make([]byte, logChunkBytes)
	for i := range text {
		text[i] = 'a' + byte(i%26)
	}
	text[len(text)-1] = '\n'
	chunks := logOverrun * maxBytes / logChunkBytes
	step := fakeStep{Output: make([]fakeOutput, chunks)}
	for i := range chunks {
		step.Output[i] = fakeOutput{Stream: "stdout", Data: string(text)}
	}
	raw, err := json.Marshal(map[string][]fakeStep{"Steps": {step}})
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func (w *loadWorld) createJob(ctx context.Context, s *Session, name string) (string, error) {
	r := w.send(ctx, request{Method: http.MethodPost, Path: w.orgPath("/jobs"), Session: s, Body: map[string]any{
		"Name": name,
		"Spec": map[string]any{"Image": benchImage, "Steps": []map[string]string{{"Name": "write", "Run": "make logs"}}},
	}})
	if err := r.Failure(); err != nil {
		return "", fmt.Errorf("create the job %q: %w", name, err)
	}
	var created jobDetail
	if err := r.Decode(&created); err != nil {
		return "", fmt.Errorf("read the job %q: %w", name, err)
	}
	if created.Job.ID == "" {
		return "", fmt.Errorf("create the job %q: no id in the answer", name)
	}
	return created.Job.ID, nil
}

func (w *loadWorld) waitJob(ctx context.Context, s *Session, id string, alive func() error) (string, error) {
	deadline := time.Now().Add(logJobWait)
	for time.Now().Before(deadline) {
		r := w.send(ctx, request{Method: http.MethodGet, Path: w.orgPath("/jobs/" + id), Session: s})
		var d jobDetail
		if r.Failure() == nil && r.Decode(&d) == nil && terminal[d.Job.State] {
			return d.Job.State, nil
		}
		if err := alive(); err != nil {
			return "", fmt.Errorf("job %s cannot finish: %w", id, err)
		}
		if err := sleep(ctx, logPollEvery); err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("job %s did not finish in %s", id, logJobWait)
}

type logTotals struct {
	Bytes     int64
	Truncated bool
	Pages     int
}

func (w *loadWorld) readLog(ctx context.Context, s *Session, id string) (logTotals, error) {
	var out logTotals
	from := int64(1)
	for {
		path := w.orgPath("/jobs/"+id+"/logs") + "?Limit=" + strconv.Itoa(logPageLimit) + "&FromSeq=" + strconv.FormatInt(from, 10)
		r := w.send(ctx, request{Method: http.MethodGet, Path: path, Session: s})
		if r.Status == http.StatusTooManyRequests {
			if err := sleep(ctx, logRetryFallback); err != nil {
				return out, err
			}
			continue
		}
		if err := r.Failure(); err != nil {
			return out, fmt.Errorf("read the log of job %s: %w", id, err)
		}
		var page struct {
			Truncated bool
			NextSeq   int64
			Chunks    []struct{ Text string }
		}
		if err := r.Decode(&page); err != nil {
			return out, err
		}
		out.Pages++
		out.Truncated = page.Truncated
		for _, c := range page.Chunks {
			out.Bytes += int64(len(c.Text))
		}
		if page.NextSeq == 0 {
			return out, nil
		}
		from = page.NextSeq
	}
}

type download struct {
	Status int
	Bytes  int64
	Took   time.Duration
}

func (w *loadWorld) downloadLoop(ctx context.Context, s *Session, id string, out *[]download, mu *sync.Mutex) {
	for ctx.Err() == nil {
		r := w.send(ctx, request{Method: http.MethodGet, Path: w.orgPath("/jobs/" + id + "/logs/raw"), Session: s})
		if ctx.Err() != nil {
			return
		}
		mu.Lock()
		*out = append(*out, download{Status: r.Status, Bytes: int64(len(r.Body)), Took: r.Took})
		mu.Unlock()
		if sleep(ctx, logDownloadPause) != nil {
			return
		}
	}
}

func runLogs(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	jobs := w.Scale.LogJobs
	runners := &Runners{Binary: w.Opts.Runner, Dir: w.Opts.Work + "/log-runners", URL: w.Srv.BaseURL()}
	if _, err := os.Stat(w.Opts.Runner); err != nil {
		res.Skipped = true
		res.Note("skipped: no runner binary at %s; build one with `go build -tags dhowtest ./apps/runner/cmd/dhow-runner`", w.Opts.Runner)
		return
	}
	defer runners.Stop()
	capacities := split(jobs + 1)
	if err := runners.Register(ctx, w.API, &w.Owner, w.Org, w.Password, len(capacities)); err != nil {
		res.Problem = "register the runner: " + err.Error()
		return
	}
	if err := writeLoadRecording(runners.recording(), w.Scale.LogMaxBytes); err != nil {
		res.Problem = err.Error()
		return
	}
	if err := runners.Start(capacities); err != nil {
		res.Problem = "start the runner: " + err.Error()
		return
	}
	sessions := make([]*Session, jobs)
	for i := range jobs {
		s, err := w.Session(ctx, i)
		if err != nil {
			res.Problem = err.Error()
			return
		}
		sessions[i] = s
	}
	seedID, err := w.createJob(ctx, sessions[0], logSeedName)
	if err == nil {
		_, err = w.waitJob(ctx, sessions[0], seedID, runners.Alive)
	}
	if err != nil {
		res.Problem = "the seed job: " + err.Error()
		return
	}
	seed, err := w.readLog(ctx, sessions[0], seedID)
	if err != nil {
		res.Problem = err.Error()
		return
	}
	wave, downloads := w.writeWhileDownloading(ctx, sessions, seedID, runners.Alive)
	judgeLogs(res, w.Scale.LogMaxBytes, seed, wave, downloads, w.Srv.Alive() == nil && runners.Alive() == nil)
}

type logWave struct {
	States   []string
	Totals   []logTotals
	Wall     time.Duration
	Failures []string
}

func (w *loadWorld) writeWhileDownloading(ctx context.Context, sessions []*Session, seedID string, alive func() error) (logWave, []download) {
	var mu sync.Mutex
	var downloads []download
	dlCtx, stopDownloads := context.WithCancel(ctx)
	var dl sync.WaitGroup
	for i := range w.Scale.LogDownloads {
		dl.Go(func() { w.downloadLoop(dlCtx, sessions[i%len(sessions)], seedID, &downloads, &mu) })
	}
	wave := logWave{States: make([]string, len(sessions)), Totals: make([]logTotals, len(sessions))}
	start := time.Now()
	var wg sync.WaitGroup
	var errMu sync.Mutex
	for i, s := range sessions {
		wg.Go(func() {
			id, err := w.createJob(ctx, s, "log-"+strconv.Itoa(i))
			if err == nil {
				wave.States[i], err = w.waitJob(ctx, s, id, alive)
			}
			if err == nil && i < logSampledJobs {
				wave.Totals[i], err = w.readLog(ctx, s, id)
			}
			if err != nil {
				errMu.Lock()
				wave.Failures = append(wave.Failures, err.Error())
				errMu.Unlock()
			}
		})
	}
	wg.Wait()
	wave.Wall = time.Since(start)
	stopDownloads()
	dl.Wait()
	return wave, downloads
}

func judgeLogWave(res *ScenarioResult, wave logWave) {
	succeeded := 0
	for _, s := range wave.States {
		if s == "succeeded" {
			succeeded++
		}
	}
	res.Check("every concurrent job finishes", len(wave.Failures) == 0 && succeeded == len(wave.States), "%d of %d succeeded; %v", succeeded, len(wave.States), wave.Failures)
	res.Metric("jobs writing at once", "jobs", float64(len(wave.States)))
	res.Metric("time for all jobs to finish", "s", wave.Wall.Seconds())
	var sum int64
	for i := 0; i < min(logSampledJobs, len(wave.Totals)); i++ {
		sum += wave.Totals[i].Bytes
	}
	res.Metric("log bytes stored by the sampled jobs", "MiB", float64(sum)/(1<<20))
}

func judgeLogs(res *ScenarioResult, maxBytes int, seed logTotals, wave logWave, downloads []download, healthy bool) {
	judgeLogWave(res, wave)
	res.Check("the server and the runner are still running", healthy, "checked after the wave")
	res.Check("the seed log stops at the limit and says so", seed.Truncated && seed.Bytes <= int64(maxBytes)+logChunkSlack && seed.Bytes >= int64(maxBytes)/logTruncatedAtLeast, "%d bytes read, truncated=%v, limit %d", seed.Bytes, seed.Truncated, maxBytes)
	for i := 0; i < min(logSampledJobs, len(wave.Totals)); i++ {
		t := wave.Totals[i]
		res.Check(fmt.Sprintf("job %d log stops at the limit and says so", i), t.Truncated && t.Bytes <= int64(maxBytes)+logChunkSlack && t.Bytes >= int64(maxBytes)/logTruncatedAtLeast, "%d bytes read, truncated=%v, limit %d", t.Bytes, t.Truncated, maxBytes)
	}
	statuses := make([]int, len(downloads))
	var good, wrong int
	var took Latencies
	for i, d := range downloads {
		statuses[i] = d.Status
		if d.Status == http.StatusOK {
			good++
			took = append(took, d.Took)
			if d.Bytes != seed.Bytes {
				wrong++
			}
		}
	}
	counts := StatusCounts(statuses)
	res.Check("downloads during the writes answer 200 or 429", len(Unexpected(counts, http.StatusOK, http.StatusTooManyRequests)) == 0, "%s", FormatCounts(counts))
	res.Check("at least one download finished", good > 0, "%d finished", good)
	res.Check("every finished download has the whole log", wrong == 0, "%d of %d had a different size from the %d bytes the log page API reports", wrong, good, seed.Bytes)
	res.Metric("downloads finished while the jobs wrote", "downloads", float64(good))
	res.Metric("download p50", "ms", took.Millis(0.50))
	res.Metric("download p99", "ms", took.Millis(0.99))
	res.Metric("seed log size", "MiB", float64(seed.Bytes)/(1<<20))
}
