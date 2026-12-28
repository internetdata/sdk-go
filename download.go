package internetdata

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/internetdata/sdk-go/v3/internal/api"
)

// DownloadURL is the time-limited URL for one database file.
//
// The API answers 302 to object storage and the redirect is NOT followed: the
// URL is returned so a caller can decide how to transfer a file that runs to
// gigabytes, hand it to a downloader, or pass it on without passing on the API
// key. The link is presigned and so authorizes itself. It only has to be valid
// when a transfer starts, so one already running isn't cut off when it lapses.
func (d *DatabaseAPI) DownloadURL(ctx context.Context, id string, format Format) (string, error) {
	return d.downloadURL(ctx, id, format, "")
}

func (d *DatabaseAPI) downloadURL(
	ctx context.Context, id string, format Format, build string,
) (string, error) {
	if err := checkFormat(format); err != nil {
		return "", err
	}
	params := &api.DownloadDatabaseV2Params{ID: id, Format: api.DatabaseFormat(format)}
	if build != "" {
		params.Build = &build
	}
	ctx = withoutRedirects(ctx)
	return withRetry(ctx, d.retries, func() (string, error) {
		res, err := d.api.DownloadDatabaseV2(ctx, params)
		if err != nil {
			return "", errorFromTransport(withoutLink(err, ""))
		}
		body, err := readBody(res)
		if err != nil {
			return "", err
		}
		switch {
		case res.StatusCode == http.StatusFound:
			location := res.Header.Get("Location")
			if location == "" {
				return "", unreadable(res.StatusCode, "redirect carried no Location header")
			}
			if !wholeURL(location) {
				return "", unreadable(res.StatusCode, "redirect carried no whole http(s) URL in its Location header")
			}
			return location, nil
		// The link answering in place of its redirect is something in the way,
		// not the caller's mistake, so it is retried; through v2.6.0 it was a
		// bad_request sent once.
		case res.StatusCode >= 200 && res.StatusCode <= 299:
			return "", unreadable(res.StatusCode, "expected a redirect to object storage")
		}
		return "", errorFromResponse(res.StatusCode, res.Header, body)
	})
}

// wholeURL reports whether link names an http or https scheme and a host. A
// relative or scheme-less one means something only to whoever resolves it, which
// a caller handed the link cannot.
func wholeURL(link string) bool {
	parsed, err := url.Parse(link)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != ""
}

// Download streams one database file into dst and returns the bytes written.
//
// Nothing beyond a single chunk is ever held in memory, whatever the file
// weighs. The transfer takes its deadline from ctx rather than from the HTTP
// client's Timeout, which would cap the whole body: 30 seconds is a sane bound
// on a catalog read and the wrong one on a gigabyte.
//
// A failure DURING the transfer is returned as it happened rather than wrapped
// in an *Error: a reset socket and a full disk are different problems, and only
// one of them is ours.
func (d *DatabaseAPI) Download(ctx context.Context, id string, format Format, dst io.Writer) (int64, error) {
	return d.download(ctx, id, format, dst, "")
}

func (d *DatabaseAPI) download(
	ctx context.Context, id string, format Format, dst io.Writer, build string,
) (int64, error) {
	res, err := d.fetchFile(ctx, id, format, build)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return io.Copy(dst, res.Body)
}

// DownloadFile writes one database file to path and returns the bytes written.
//
// The bytes land in a neighboring .part file that is renamed on completion, so
// a transfer that dies half way leaves no truncated file that reads as a whole
// database, and a failed refresh cannot destroy the copy already there.
// Otherwise identical to Download.
func (d *DatabaseAPI) DownloadFile(
	ctx context.Context, id string, format Format, path string,
) (int64, error) {
	return d.downloadFile(ctx, id, format, path, "")
}

func (d *DatabaseAPI) downloadFile(
	ctx context.Context, id string, format Format, path string, build string,
) (int64, error) {
	res, err := d.fetchFile(ctx, id, format, build)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()

	partial := path + ".part"
	file, err := os.Create(partial)
	if err != nil {
		return 0, err
	}
	written, err := io.Copy(file, res.Body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(partial, path)
	}
	if err != nil {
		_ = os.Remove(partial)
		return written, err
	}
	return written, nil
}

// DownloadBytes downloads one database file and hands back its bytes.
//
// This holds the ENTIRE file in memory, and the catalog spans five orders of
// magnitude, from bogon_asn_v1 at a few hundred bytes to the largest IP feeds
// at several gigabytes. Metadata publishes a Size per format; read it first, or
// use Download or DownloadFile for anything you have not measured.
func (d *DatabaseAPI) DownloadBytes(ctx context.Context, id string, format Format) ([]byte, error) {
	return d.downloadBytes(ctx, id, format, "")
}

func (d *DatabaseAPI) downloadBytes(
	ctx context.Context, id string, format Format, build string,
) ([]byte, error) {
	res, err := d.fetchFile(ctx, id, format, build)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.ContentLength < 0 {
		return io.ReadAll(res.Body)
	}
	return readDeclared(res.Body, res.ContentLength, maxPrealloc)
}

const (
	// The most DownloadBytes allocates up front from a declared Content-Length.
	maxPrealloc = 64 << 20
	// What a full buffer grows by, at most, past what has arrived.
	growFactor = 8
)

// readDeclared reads a body of the length its server declared into one buffer of
// exactly that length, so a file is held once: io.ReadAll's last grow alone
// costs twice the file, and a Buffer sized to the length grows again before it
// sees the end when a body hands over its last bytes and its end in two reads,
// as HTTP/2 does.
//
// The length is the server's word, so the first allocation stops at prealloc:
// make([]byte, 1<<62) panics with "makeslice: len out of range", and a length
// the machine cannot hold is a fatal out of memory that nothing recovers. A
// buffer that fills grows to the declared length, by at most growFactor times
// what has arrived, so a length the server cannot back costs a bounded
// allocation.
func readDeclared(body io.Reader, declared, prealloc int64) ([]byte, error) {
	if declared > math.MaxInt {
		return nil, fmt.Errorf("internetdata: a %d byte download is past what this platform can hold", declared)
	}
	buf := make([]byte, 0, min(declared, prealloc))
	for int64(len(buf)) < declared {
		if len(buf) == cap(buf) {
			grown := make([]byte, len(buf), grownCapacity(len(buf), declared))
			copy(grown, buf)
			buf = grown
		}
		n, err := body.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err != nil && int64(len(buf)) < declared {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	// A body that goes on past its length is not the object that was declared.
	var extra [1]byte
	if n, err := io.ReadFull(body, extra[:]); n > 0 {
		return nil, io.ErrUnexpectedEOF
	} else if err != io.EOF {
		return nil, err
	}
	return buf, nil
}

func grownCapacity(arrived int, declared int64) int64 {
	return min(declared, int64(arrived)*growFactor)
}

// A download link's query is a signature, a credential while it lasts, and an
// error's text ends up in logs. net/http puts the whole URL in the error it
// returns, and quotes a Location header it cannot parse, so the error names the
// host alone. A transport of the app's own may quote the link too.
func withoutLink(err error, link string) error {
	var failed *url.Error
	if !errors.As(err, &failed) {
		return err
	}
	host := ""
	if parsed, parseErr := url.Parse(failed.URL); parseErr == nil && parsed.Host != "" {
		host = parsed.Scheme + "://" + parsed.Host
	}
	cause := failed.Err
	switch text := cause.Error(); {
	case strings.HasPrefix(text, "failed to parse Location header"):
		cause = errors.New("failed to parse the redirect's Location header")
	// A response header net/http cannot read is quoted whole in its error, and
	// the link travels in one.
	case strings.Contains(text, "malformed MIME header"), quotesQuery(text, link), quotesQuery(text, failed.URL):
		cause = hiddenCause{cause}
	}
	return &url.Error{Op: failed.Op, URL: host, Err: cause}
}

func quotesQuery(text, link string) bool {
	_, query, _ := strings.Cut(link, "?")
	return query != "" && strings.Contains(text, query)
}

// hiddenCause keeps what a cause is, for errors.Is and a timeout check, and none
// of what it says.
type hiddenCause struct{ cause error }

func (h hiddenCause) Error() string {
	return "the transport failed, and its error is left out since it held the download link"
}

func (h hiddenCause) Is(target error) bool { return errors.Is(h.cause, target) }

func (h hiddenCause) Timeout() bool {
	var timed interface{ Timeout() bool }
	return errors.As(h.cause, &timed) && timed.Timeout()
}

// The 302 is followed as a SECOND, unauthenticated request rather than by
// loosening the redirect guard: the presigned URL authorizes itself, so
// forwarding the API key would hand a credential to a host with no business
// holding it. The key rides a request editor on the generated client, which
// this request does not go through.
func (d *DatabaseAPI) fetchFile(
	ctx context.Context, id string, format Format, build string,
) (*http.Response, error) {
	link, err := d.downloadURL(ctx, id, format, build)
	if err != nil {
		return nil, err
	}
	return withRetry(ctx, d.retries, func() (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return nil, errorFromTransport(withoutLink(err, link))
		}
		req.Header.Set("User-Agent", userAgent())
		res, err := d.transfer.Do(req)
		if err != nil {
			return nil, errorFromTransport(withoutLink(err, link))
		}
		if res.StatusCode != http.StatusOK {
			// Left unread: the status is what separates a lapsed link from a
			// refused one, and nothing bounds the size of an error body.
			res.Body.Close()
			failure := errorFromResponse(res.StatusCode, res.Header, nil)
			failure.Message = fmt.Sprintf(
				"object storage refused the download link with status %d", res.StatusCode)
			return nil, failure
		}
		return res, nil
	})
}

// AtBuild is the four download calls for one build of each database, by the
// name a database.updated webhook gives it ("20261105.0t53s5"), so the file is
// the one whose sha256 the webhook carries; DatabaseAPI's own fetch the build
// that is live, as does an empty name. A build is kept 7 days; past that the
// call fails as KindBadRequest with the message BUILD_GONE, sent once.
func (d *DatabaseAPI) AtBuild(name string) *BuildDownloads {
	return &BuildDownloads{db: d, build: name}
}

// BuildDownloads downloads the build AtBuild named, with the same four methods
// and signatures as DatabaseAPI.
type BuildDownloads struct {
	db    *DatabaseAPI
	build string
}

// DownloadURL is DatabaseAPI.DownloadURL for this build.
func (b *BuildDownloads) DownloadURL(ctx context.Context, id string, format Format) (string, error) {
	return b.db.downloadURL(ctx, id, format, b.build)
}

// Download is DatabaseAPI.Download for this build.
func (b *BuildDownloads) Download(
	ctx context.Context, id string, format Format, dst io.Writer,
) (int64, error) {
	return b.db.download(ctx, id, format, dst, b.build)
}

// DownloadFile is DatabaseAPI.DownloadFile for this build.
func (b *BuildDownloads) DownloadFile(
	ctx context.Context, id string, format Format, path string,
) (int64, error) {
	return b.db.downloadFile(ctx, id, format, path, b.build)
}

// DownloadBytes is DatabaseAPI.DownloadBytes for this build.
func (b *BuildDownloads) DownloadBytes(ctx context.Context, id string, format Format) ([]byte, error) {
	return b.db.downloadBytes(ctx, id, format, b.build)
}
