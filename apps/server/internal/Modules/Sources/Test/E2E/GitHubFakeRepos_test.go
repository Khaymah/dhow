package e2e_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

func (f *fakeGitHub) repoRoute(w http.ResponseWriter, r *http.Request, c fakeCall) {
	f.mu.Lock()
	_, ok := f.tokens[c.Bearer]
	f.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path := r.URL.Path
	f.mu.Lock()
	name, listed := f.repoName, append([]int64(nil), f.repoIDs...)
	f.mu.Unlock()
	repo := map[string]any{"id": fakeRepoID, "full_name": name, "default_branch": "main", "private": true}
	byID := "/repositories/" + strconv.FormatInt(fakeRepoID, 10)
	switch {
	case path == byID:
		writeJSON(w, http.StatusOK, repo)
	case strings.HasPrefix(path, byID+"/"):
		f.repoContent(w, r, c, strings.TrimPrefix(path, byID+"/"))
	case path == "/repositories/"+strconv.FormatInt(publicRepoID, 10):
		writeJSON(w, http.StatusOK, map[string]any{"id": publicRepoID, "full_name": "pub/lib", "default_branch": "main", "private": false})
	case strings.HasPrefix(path, "/repositories/"):
		w.WriteHeader(http.StatusNotFound)
	case path == "/installation/repositories":
		f.pageOfRepositories(w, r, repo, listed)
	case strings.HasPrefix(path, "/repos/"+name+"/"):
		f.repoContent(w, r, c, strings.TrimPrefix(path, "/repos/"+name+"/"))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeGitHub) repoContent(w http.ResponseWriter, r *http.Request, c fakeCall, rest string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasPrefix(rest, "git/ref/"):
		sha, ok := f.heads["refs/"+strings.TrimPrefix(rest, "git/ref/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"object": map[string]any{"type": "commit", "sha": sha}})
	case strings.HasPrefix(rest, "pulls/"):
		number, _ := strconv.Atoi(strings.TrimPrefix(rest, "pulls/"))
		pull, ok := f.pulls[number]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, pull)
	case strings.HasPrefix(rest, "contents/"):
		body, ok := f.files[strings.TrimPrefix(rest, "contents/")+"@"+r.URL.Query().Get("ref")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	case strings.HasPrefix(rest, "commits/") && strings.Contains(rest, "/check-runs"):
		f.listRuns(w)
	case rest == "check-runs" && r.Method == http.MethodPost:
		f.createRun(w, c)
	case strings.HasPrefix(rest, "check-runs/") && r.Method == http.MethodPatch:
		f.patchRun(w, c, strings.TrimPrefix(rest, "check-runs/"))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeGitHub) listRuns(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, run := range f.runs {
		list = append(list, map[string]any{"id": run.ID, "external_id": run.ExternalID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"total_count": len(list), "check_runs": list})
}

func (f *fakeGitHub) createRun(w http.ResponseWriter, c fakeCall) {
	var payload map[string]any
	if json.Unmarshal(c.Body, &payload) != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	f.nextRun++
	external, _ := payload["external_id"].(string)
	f.runs = append(f.runs, &fakeRun{ID: f.nextRun, ExternalID: external, Payload: payload})
	writeJSON(w, http.StatusCreated, map[string]any{"id": f.nextRun})
}

func (f *fakeGitHub) patchRun(w http.ResponseWriter, c fakeCall, idText string) {
	id, _ := strconv.ParseInt(idText, 10, 64)
	var payload map[string]any
	if json.Unmarshal(c.Body, &payload) != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	for _, run := range f.runs {
		if run.ID == id {
			for k, v := range payload {
				run.Payload[k] = v
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": id})
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *fakeGitHub) pageOfRepositories(w http.ResponseWriter, r *http.Request, repo map[string]any, listed []int64) {
	f.mu.Lock()
	extras := f.extraRepos
	f.mu.Unlock()
	total := extras
	if slices.Contains(listed, fakeRepoID) {
		total++
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if size <= 0 || page <= 0 {
		size, page = 30, 1
	}
	items := []any{}
	for i := (page - 1) * size; i < min(page*size, total); i++ {
		if i < extras {
			items = append(items, map[string]any{"id": 100000 + i, "full_name": "bulk/r" + strconv.Itoa(i), "default_branch": "main", "private": true})
			continue
		}
		items = append(items, repo)
	}
	writeJSON(w, http.StatusOK, map[string]any{"total_count": total, "repositories": items})
}
