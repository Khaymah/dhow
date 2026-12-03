package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	ingestGlobalMax    = 8
	ingestPerOrgMax    = 2
	ingestPerNetMax    = 2
	uploadChunk        = 64 << 10
	uploadChunkPause   = 150 * time.Millisecond
	ingestBranch       = "main"
	ingestFirstNetwork = 5000
	ingestOneNetwork   = "172.31.200.7"
)

type slowReader struct {
	data  []byte
	chunk int
	pause time.Duration
	first bool
}

func (s *slowReader) Read(p []byte) (int, error) {
	if len(s.data) == 0 {
		return 0, io.EOF
	}
	if s.first {
		time.Sleep(s.pause)
	}
	s.first = true
	n := min(len(p), s.chunk, len(s.data))
	copy(p, s.data[:n])
	s.data = s.data[n:]
	return n, nil
}

func ingestExpected(orgs int) int { return min(orgs*ingestPerOrgMax, ingestGlobalMax) }

type artifact struct {
	Body   []byte
	Digest string
	Sha    string
	Name   string
}

func newArtifact(n, size int) (artifact, error) {
	pad := make([]byte, size)
	if _, err := rand.Read(pad); err != nil {
		return artifact{}, err
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "payload.bin", Mode: 0o600, Size: int64(len(pad)), Typeflag: tar.TypeReg}); err != nil {
		return artifact{}, err
	}
	if _, err := tw.Write(pad); err != nil {
		return artifact{}, err
	}
	if err := tw.Close(); err != nil {
		return artifact{}, err
	}
	if err := gz.Close(); err != nil {
		return artifact{}, err
	}
	sum := sha256.Sum256(buf.Bytes())
	sha := sha256.Sum256(pad[:16])
	return artifact{Body: buf.Bytes(), Digest: hex.EncodeToString(sum[:]), Sha: hex.EncodeToString(sha[:20]), Name: "bench-" + strconv.Itoa(n) + ".tgz"}, nil
}

type ingestTarget struct {
	Org   string
	Token string
}

func (w *loadWorld) createIngestTargets(ctx context.Context, orgs, tokens int) ([][]ingestTarget, error) {
	out := make([][]ingestTarget, orgs)
	for o := range orgs {
		r := w.send(ctx, request{
			Method: http.MethodPost, Path: "/api/v1/organizations", Session: &w.Owner,
			Body: map[string]string{"Name": "Ingest " + strconv.Itoa(o), "Slug": "ingest-" + strconv.Itoa(o)},
		})
		if err := r.Failure(); err != nil {
			return nil, fmt.Errorf("create organization %d: %w", o, err)
		}
		var org struct {
			ID           string
			Organization struct{ ID string }
		}
		if err := r.Decode(&org); err != nil {
			return nil, fmt.Errorf("create organization %d: %w", o, err)
		}
		orgID := org.ID
		if orgID == "" {
			orgID = org.Organization.ID
		}
		p := w.send(ctx, request{
			Method: http.MethodPost, Path: "/api/v1/organizations/" + orgID + "/projects", Session: &w.Owner,
			Body: map[string]string{"Name": "Ingest", "Slug": "ingest"},
		})
		var project struct{ ID string }
		if err := p.Failure(); err != nil {
			return nil, fmt.Errorf("create the project of organization %d: %w", o, err)
		}
		if err := p.Decode(&project); err != nil {
			return nil, fmt.Errorf("read the project of organization %d: %w", o, err)
		}
		for t := range tokens {
			tr := w.send(ctx, request{
				Method: http.MethodPost, Path: "/api/v1/organizations/" + orgID + "/projects/" + project.ID + "/ingest-tokens", Session: &w.Owner,
				Body: map[string]any{
					"Name":          "load-" + strconv.Itoa(t),
					"RefPatterns":   []map[string]string{{"Kind": "branch", "Pattern": ingestBranch}},
					"CurrentFactor": map[string]string{"Method": "password", "Password": w.Password},
				},
			})
			var created struct{ Value string }
			if err := tr.Failure(); err != nil {
				return nil, fmt.Errorf("create ingest token %d of organization %d: %w", t, o, err)
			}
			if err := tr.Decode(&created); err != nil {
				return nil, fmt.Errorf("read ingest token %d of organization %d: %w", t, o, err)
			}
			if created.Value == "" {
				return nil, fmt.Errorf("ingest token %d of organization %d came back with no value", t, o)
			}
			out[o] = append(out[o], ingestTarget{Org: orgID, Token: created.Value})
		}
	}
	return out, nil
}

type upload struct {
	Org    int
	Status int
	Code   string
	Retry  string
	Took   time.Duration
}

func (w *loadWorld) put(ctx context.Context, org int, t ingestTarget, a artifact, ip string) upload {
	header := http.Header{
		"Authorization":          {"Bearer " + t.Token},
		"Dhow-Ingest-Name":       {a.Name},
		"Dhow-Ingest-Ref":        {ingestBranch},
		"Dhow-Ingest-Sha":        {a.Sha},
		"Dhow-Ingest-Trigger":    {"false"},
		"Content-Type":           {"application/gzip"},
		"X-Content-Type-Options": {"nosniff"},
	}
	body := &slowReader{data: a.Body, chunk: uploadChunk, pause: uploadChunkPause}
	r := w.send(ctx, request{Method: http.MethodPut, Path: "/ingest/v1/artifacts/" + a.Digest, IP: ip, Header: header, Raw: body, Length: int64(len(a.Body))})
	return upload{Org: org, Status: r.Status, Code: r.Code, Retry: r.Header.Get("Retry-After"), Took: r.Took}
}

func (w *loadWorld) uploadAll(ctx context.Context, targets [][]ingestTarget, size int, ip func(n int) string) ([]upload, error) {
	var jobs []func() upload
	n := 0
	for o, org := range targets {
		for _, t := range org {
			a, err := newArtifact(n, size)
			if err != nil {
				return nil, err
			}
			address := ip(n)
			jobs = append(jobs, func() upload { return w.put(ctx, o, t, a, address) })
			n++
		}
	}
	out := make([]upload, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Go(func() { out[i] = job() })
	}
	wg.Wait()
	return out, nil
}

func countUploads(ups []upload) (accepted int, perOrg map[int]int, counts map[int]int, noCode, noRetry int) {
	perOrg, counts = map[int]int{}, map[int]int{}
	for _, u := range ups {
		counts[u.Status]++
		if u.Status == http.StatusCreated || u.Status == http.StatusOK {
			accepted++
			perOrg[u.Org]++
			continue
		}
		if u.Code == "" {
			noCode++
		}
		if u.Retry == "" {
			noRetry++
		}
	}
	return accepted, perOrg, counts, noCode, noRetry
}

func runArtifacts(ctx context.Context, w *loadWorld, res *ScenarioResult) {
	orgs, per := w.Scale.ArtifactOrgs, w.Scale.ArtifactUploadsPerOrg
	targets, err := w.createIngestTargets(ctx, orgs, per)
	if err != nil {
		res.Problem = err.Error()
		return
	}
	size := w.Scale.ArtifactBytes
	start := time.Now()
	many, err := w.uploadAll(ctx, targets, size, func(n int) string { return hookClientIP(ingestFirstNetwork + n*netsPerOctet) })
	if err != nil {
		res.Problem = err.Error()
		return
	}
	wall := time.Since(start)
	one := make([][]ingestTarget, orgs)
	for o := range orgs {
		one[o] = targets[o][:1]
	}
	sameNet, err := w.uploadAll(ctx, one, size, func(int) string { return ingestOneNetwork })
	if err != nil {
		res.Problem = err.Error()
		return
	}
	last, err := w.uploadAll(ctx, [][]ingestTarget{targets[0][:1]}, size, func(int) string { return hookClientIP(ingestFirstNetwork - 1) })
	if err != nil {
		res.Problem = err.Error()
		return
	}
	judgeArtifacts(res, orgs, many, sameNet, last, wall, size)
}

func judgeArtifacts(res *ScenarioResult, orgs int, many, sameNet, last []upload, wall time.Duration, size int) {
	accepted, perOrg, counts, noCode, noRetry := countUploads(many)
	worstOrg := 0
	for _, n := range perOrg {
		worstOrg = max(worstOrg, n)
	}
	allowed := []int{http.StatusCreated, http.StatusTooManyRequests, http.StatusServiceUnavailable}
	res.Check("uploads at the same time answer 201, 429 or 503", len(Unexpected(counts, allowed...)) == 0, "%s", FormatCounts(counts))
	res.Check("no more than the server-wide limit run at once", accepted <= ingestGlobalMax, "%d accepted, the limit is %d", accepted, ingestGlobalMax)
	res.Check("no organization runs more than its share", worstOrg <= ingestPerOrgMax, "the most one organization ran was %d, the limit is %d", worstOrg, ingestPerOrgMax)
	res.Check("the limits are used in full", accepted == ingestExpected(orgs), "%d accepted, %d expected from %d organizations", accepted, ingestExpected(orgs), orgs)
	res.Check("every refusal has an error code", noCode == 0, "%d refusals without a code", noCode)
	sameAccepted, _, sameCounts, _, _ := countUploads(sameNet)
	res.Check("one network runs no more than its limit", sameAccepted <= ingestPerNetMax && len(Unexpected(sameCounts, allowed...)) == 0, "%d accepted of %d from one address, the limit is %d; %s", sameAccepted, len(sameNet), ingestPerNetMax, FormatCounts(sameCounts))
	lastAccepted, _, lastCounts, _, _ := countUploads(last)
	res.Check("a slot is free again when the uploads end", lastAccepted == 1, "%s", FormatCounts(lastCounts))
	var refused Latencies
	for _, u := range many {
		if u.Status != http.StatusCreated {
			refused = append(refused, u.Took)
		}
	}
	res.Metric("uploads tried at once", "uploads", float64(len(many)))
	res.Metric("uploads accepted at once", "uploads", float64(accepted))
	res.Metric("refusals without Retry-After", "refusals", float64(noRetry))
	res.Metric("refusal p99", "ms", refused.Millis(0.99))
	res.Metric("upload wall time (paced slow on purpose)", "s", wall.Seconds())
	res.Metric("accepted upload throughput", "KiB/s", Ratio(float64(accepted*size)/1024, wall.Seconds()))
}
