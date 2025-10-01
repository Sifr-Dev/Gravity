// Command loadgen generates steady HTTP traffic against the Gravity sample
// app. It is deliberately boring: no external dependencies, predictable rate.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type counters struct {
	total   atomic.Int64
	ok      atomic.Int64
	failed  atomic.Int64
	errors  atomic.Int64
	latency atomic.Int64 // microseconds
}

func main() {
	url := flag.String("url", "http://sample-app/", "URL to request")
	qps := flag.Int("qps", 50, "target requests per second")
	concurrency := flag.Int("concurrency", 4, "parallel workers")
	duration := flag.Duration("duration", 0, "stop after this duration (0 = run until interrupted)")
	flag.Parse()

	if *qps <= 0 || *concurrency <= 0 {
		log.Fatal("qps and concurrency must be positive")
	}

	// Keep-alive would pin each worker to one endpoint and starve newly
	// created canary pods of traffic, so every request opens a new
	// connection. This is what makes the replica-ratio split observable.
	transport := &http.Transport{
		DisableKeepAlives: true,
		MaxIdleConns:      0,
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport}
	var c counters

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}

	perWorker := *qps / *concurrency
	if perWorker < 1 {
		perWorker = 1
	}
	interval := time.Second / time.Duration(perWorker)

	var wg sync.WaitGroup
	for i := 0; i < *concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					req, err := http.NewRequestWithContext(ctx, http.MethodGet, *url, nil)
					if err != nil {
						c.errors.Add(1)
						continue
					}
					start := time.Now()
					resp, err := client.Do(req)
					elapsed := time.Since(start)
					c.total.Add(1)
					c.latency.Add(elapsed.Microseconds())
					if err != nil {
						c.errors.Add(1)
						continue
					}
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
					if resp.StatusCode >= 500 {
						c.failed.Add(1)
					} else {
						c.ok.Add(1)
					}
				}
			}
		}()
	}

	report := time.NewTicker(10 * time.Second)
	defer report.Stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-report.C:
				printSummary(&c)
			}
		}
	}()

	wg.Wait()
	printSummary(&c)
	fmt.Println("loadgen stopped")
}

func printSummary(c *counters) {
	total := c.total.Load()
	avgMs := 0.0
	if total > 0 {
		avgMs = float64(c.latency.Load()) / float64(total) / 1000.0
	}
	fmt.Printf("requests=%d ok=%d 5xx=%d errors=%d avg_latency_ms=%.1f\n",
		total, c.ok.Load(), c.failed.Load(), c.errors.Load(), avgMs)
	_ = os.Stdout.Sync()
}
