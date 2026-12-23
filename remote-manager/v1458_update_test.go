package main

import (
	"net/http"
	"runtime"
	"strings"
	"testing"
)

// v1458LatestForEveryTag answers the question for one release with whatever is published.
type v1458LatestForEveryTag struct{ next http.Handler }

func (h v1458LatestForEveryTag) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, "/releases/tags/") {
		r.URL.Path = "/repos/demo/wrm/releases/latest"
	}
	h.next.ServeHTTP(w, r)
}

// TestV1458UpdateOtherRelease: asked for v11.8.0, GitHub answers with another complete
// release. An old one has a valid signature of its own, so only its tag gives it away.
func TestV1458UpdateOtherRelease(t *testing.T) {
	e := newUpdateEnv(t)
	e.gh.srv.Config.Handler = v1458LatestForEveryTag{e.gh.srv.Config.Handler}
	label := platformLabels(runtime.GOOS, runtime.GOARCH, buildGOARM)[0]
	for _, tag := range []string{"v11.6.0", "v11.7.0", "v11.9.0"} {
		bin := fakeScript(tag)
		asset := releaseAssetName(tag, label)
		e.gh.set(func() {
			e.gh.tag = tag
			e.gh.files = map[string][]byte{asset: bin}
			e.gh.sums = binSHA256(bin) + "  " + asset + "\n"
		})
		p := e.apply()
		if p.State != "failed" || !strings.Contains(p.Error, "answered with the release "+tag) {
			t.Errorf("%s instead of v11.8.0: %+v", tag, p)
		}
		e.exeIs("v11.7.0")
		e.noLeftovers()
	}
	// The release that was asked for still installs.
	bin := fakeScript("v11.8.0")
	e.release(bin, binSHA256(bin)+"  "+e.asset+"\n", true)
	if p := e.apply(); p.State != "restarting" {
		t.Fatalf("v11.8.0: %+v", p)
	}
	e.exeIs("v11.8.0")
}
