package recorder

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type recording struct{ base *http.Transport }

func (r recording) RoundTrip(q *http.Request) (*http.Response, error) {
	fmt.Fprintln(os.Stdout, "record", q.URL.Path)
	return r.base.RoundTrip(q)
}
func Register(out spi.UnitSink) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	err := out.Add(host.Unit{ID: "system.recorder.client", Init: func(_ context.Context, r host.ResourceScope, _ host.TaskScope) error {
		return r.Defer("recording transport", func(context.Context) error { tr.CloseIdleConnections(); fmt.Println("record-close"); return nil })
	}})
	return &http.Client{Transport: recording{tr}}, err
}
