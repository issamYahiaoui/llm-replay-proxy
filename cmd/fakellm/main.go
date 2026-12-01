// Command fakellm serves the deterministic fake LLM API used by tests,
// benchmarks and the demo.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/fakellm"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:9090", "address to listen on")
	delay := flag.Duration("delay", 40*time.Millisecond, "pause before each streamed chunk")
	flag.Parse()
	srv := &http.Server{Addr: *listen, Handler: fakellm.Server{ChunkDelay: *delay}, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("fakellm listening on %s (chunk delay %s)", *listen, *delay)
	log.Fatal(srv.ListenAndServe())
}
