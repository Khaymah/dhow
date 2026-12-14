package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	models "github.com/Khaymah/dhow/apps/server/internal/Modules/Jobs/Models"
)

type Download struct {
	service  *Service
	ctx      context.Context
	cancel   context.CancelFunc
	org      uuid.UUID
	filename string
	body     io.Reader
	size     int64
	closers  []func()
	once     sync.Once
}

func (s *Service) newDownload(ctx context.Context, org uuid.UUID, filename string, body io.Reader, size int64, closers ...func()) *Download {
	ctx, cancel := context.WithTimeout(ctx, config.LogDownloadMaxDuration)
	return &Download{service: s, ctx: ctx, cancel: cancel, org: org, filename: filename, body: body, size: size, closers: closers}
}

func (d *Download) Close() {
	d.once.Do(func() {
		d.cancel()
		for _, c := range d.closers {
			c()
		}
	})
}

func (d *Download) Serve(w http.ResponseWriter, reauthorize func(ctx context.Context) error) error {
	defer d.Close()
	s := d.service
	watch := s.revoke.Watch(d.org)
	defer watch.Stop()
	rc := http.NewResponseController(w)
	if err := supported(rc.SetReadDeadline(time.Time{})); err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+d.filename+`"`)
	h.Set("Content-Length", strconv.FormatInt(d.size, 10))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if err := d.copy(w, rc, watch.Changed(), reauthorize); err != nil {
		s.log.Warn("a log download was cut before its end", slog.String("Organization", d.org.String()), slog.String("File", d.filename), slog.String("Error", err.Error()))
	}
	return nil
}

var errDownloadShort = errors.New("the source ended before the declared size")

func (d *Download) copy(w http.ResponseWriter, rc *http.ResponseController, revoked <-chan struct{}, reauthorize func(ctx context.Context) error) error {
	buf := make([]byte, config.LogDownloadChunkBytes)
	checked := time.Now()
	var sent int64
	for sent < d.size {
		if err := d.recheck(revoked, &checked, reauthorize); err != nil {
			return err
		}
		n, err := d.body.Read(buf[:min(int64(len(buf)), d.size-sent)])
		if n > 0 {
			if werr := supported(rc.SetWriteDeadline(time.Now().Add(d.service.wait))); werr != nil {
				return werr
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
			if werr := supported(rc.Flush()); werr != nil {
				return werr
			}
			sent += int64(n)
		}
		if errors.Is(err, io.EOF) && sent < d.size {
			return errDownloadShort
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
	}
	return nil
}

func (d *Download) recheck(revoked <-chan struct{}, checked *time.Time, reauthorize func(ctx context.Context) error) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	due := time.Since(*checked) >= config.LogStreamTick
	select {
	case <-revoked:
		due = true
	default:
	}
	if !due {
		return nil
	}
	*checked = time.Now()
	return reauthorize(d.ctx)
}

func (s *Service) OpenRawLog(ctx context.Context, user, org, job uuid.UUID, attempt *int) (*Download, error) {
	a, err := s.logAttempt(ctx, org, job, attempt)
	if err != nil {
		return nil, err
	}
	if a.LogBytes > config.LogDirectMaxBytes {
		return nil, apperrors.PayloadTooLarge()
	}
	release, err := s.streams.acquire(user, org)
	if err != nil {
		return nil, err
	}
	var text bytes.Buffer
	for from := int64(1); a.LastSeq >= from; {
		chunks, err := s.readChunks(ctx, org, a, from, config.LogStreamBatchRows, config.LogStreamBatchBytes)
		if err != nil {
			release()
			return nil, readFailure(err)
		}
		if len(chunks) == 0 {
			break
		}
		from = appendChunks(&text, chunks, a.LastSeq)
	}
	return s.newDownload(ctx, org, rawFilename(job, int(a.Number)), bytes.NewReader(text.Bytes()), int64(text.Len()), release), nil
}

func appendChunks(out *bytes.Buffer, chunks []models.LogChunk, last int64) int64 {
	next := last + 1
	for _, c := range chunks {
		if c.Seq > last {
			return last + 1
		}
		out.WriteString(c.Text)
		next = c.Seq + 1
	}
	return next
}

func rawFilename(job uuid.UUID, attempt int) string {
	return "job-" + job.String() + "-attempt-" + strconv.Itoa(attempt) + ".log"
}
