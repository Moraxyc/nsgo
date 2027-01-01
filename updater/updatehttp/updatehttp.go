// Package updatehttp has package updater read release manifests and packages through the app's own *http.Client, such as one going through the proxy the app's user set, in place of the platform's HTTP client: on Linux, libsoup 3 is then not needed for updates. Only an app that imports it links net/http.
package updatehttp

import (
	"context"
	"io"
	"net/http"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Use has every request for update manifests and packages go through client, from the next one on; nil restores the platform's HTTP client. The updater follows redirects itself, only to https URLs, so client's own CheckRedirect never runs, and client's Timeout, if any, bounds each request, beside the updater's own deadline for a check and its stall timeout for a download.
func Use(client *http.Client) {
	if client == nil {
		driver.SetUpdateHTTP(nil)
		return
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	driver.SetUpdateHTTP(func(ctx context.Context, url string, header map[string][]string, body io.Writer, progress func(loaded, total int64)) (int, map[string][]string, error) {
		return get(ctx, &c, url, header, body, progress)
	})
}

// get sends one GET of url through c and writes a 200 or 206 answer's body to body.
func get(ctx context.Context, c *http.Client, url string, header map[string][]string, body io.Writer, progress func(loaded, total int64)) (int, map[string][]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range header {
		req.Header[http.CanonicalHeaderKey(k)] = append([]string(nil), v...)
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return resp.StatusCode, resp.Header, nil
	}
	w := &counter{w: body, total: resp.ContentLength, progress: progress}
	_, err = io.Copy(w, resp.Body)
	return resp.StatusCode, resp.Header, err
}

// counter reports the bytes written through it.
type counter struct {
	w        io.Writer
	loaded   int64
	total    int64
	progress func(loaded, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.loaded += int64(n)
	if c.progress != nil && n > 0 {
		c.progress(c.loaded, max(c.total, 0))
	}
	return n, err
}
