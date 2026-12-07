package protocolprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type PlannedImages interface {
	CheckImage(context.Context) error
	SignImage(context.Context, string, time.Time) (string, error)
}
type Request = struct {
	ByteCount *int64
	Metadata  string
}
type Grant = struct{ Destination string }
type Stream interface {
	Reserve(context.Context, Request) (Grant, error)
}

type Query = struct{ Keyword string }
type Candidates = struct{ IDs []int64 }
type Projection = struct {
	VideoID                            int64
	Title, Description, Category, Tags json.RawMessage
}
type Search interface {
	Enabled() bool
	Candidates(context.Context, Query) (Candidates, error)
}
type Index interface {
	Enabled() bool
	Publish(context.Context, Projection) error
	Delete(context.Context, int64) error
}

func checkIndex(ctx context.Context, reader Search, writer Index) error {
	if !reader.Enabled() || !writer.Enabled() {
		return errors.New("index disabled")
	}
	search := func(want ...int64) error {
		result, err := reader.Candidates(ctx, Query{Keyword: "matrix"})
		got := result.IDs
		if err != nil {
			return err
		}
		if got == nil || !slices.Equal(got, want) {
			return fmt.Errorf("search got %v, want %v", got, want)
		}
		return nil
	}
	if err := search(); err != nil {
		return err
	}
	if err := writer.Publish(ctx, Projection{VideoID: 17, Title: json.RawMessage(`"matrix"`)}); err != nil {
		return err
	}
	if err := search(17); err != nil {
		return err
	}
	if err := writer.Delete(ctx, 17); err != nil {
		return err
	}
	return search()
}

func Register(out spi.UnitSink, c *http.Client, images PlannedImages, stream Stream, reader Search, writer Index) error {
	return out.Add(host.Unit{ID: "integrations.protocolprobe.run", Start: func(ctx context.Context, _ host.ResourceScope, _ host.TaskScope) error {
		if c.Timeout != 0 {
			return errors.New("provider changed the client timeout")
		}
		base := os.Getenv("LOCAL_UPSTREAM")
		mode := os.Getenv("MEDIA_SCENARIO")
		if mode == "untrusted-tls" {
			if _, err := stream.Reserve(ctx, Request{ByteCount: new(int64(8)), Metadata: "name ZmlsZQ=="}); err == nil || !strings.Contains(err.Error(), "certificate") {
				return fmt.Errorf("untrusted TLS: %w", err)
			}
			fmt.Println("observed", mode)
			return nil
		}
		imageCtx, cancel := context.WithTimeout(ctx, timeout(mode))
		issued := time.Now().UTC()
		id := fmt.Sprintf("avatar-17-%032x-%d", 1, issued.UnixMilli())
		expires := issued.Add(660 * time.Second)
		err := images.CheckImage(imageCtx)
		if err != nil {
			cancel()
			return errors.New("unexpected planned avatar name or expiry")
		}
		url, imageErr := images.SignImage(imageCtx, id, expires)
		cancel()
		streamCtx, cancel := context.WithTimeout(ctx, timeout(mode))
		grant, streamErr := stream.Reserve(streamCtx, Request{ByteCount: new(int64(8)), Metadata: "name ZmlsZQ=="})
		loc := grant.Destination
		cancel()
		switch mode {
		case "success":
			if err := checkIndex(ctx, reader, writer); err != nil {
				return err
			}
			if imageErr != nil || url != base+"/direct" || streamErr != nil || loc != base+"/upload" {
				return fmt.Errorf("success results: %v %v", imageErr, streamErr)
			}
		case "refused":
			if imageErr == nil || imageErr.Error() != "Images direct upload unavailable" || streamErr == nil || streamErr.Error() != "stream upload location unavailable" || url != "" || loc != "" {
				return errors.New("refusal shape changed")
			}
		case "slow":
			if !errors.Is(imageErr, context.DeadlineExceeded) || !errors.Is(streamErr, context.DeadlineExceeded) {
				return errors.New("deadline did not propagate")
			}
		default:
			return errors.New("unknown media scenario")
		}
		fmt.Println("observed", mode)
		return nil
	}})
}
func timeout(mode string) time.Duration {
	if mode == "slow" {
		return 800 * time.Millisecond
	}
	return 5 * time.Second
}
