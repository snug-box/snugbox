package cli

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"snugbox.dev/snugbox/agent/internal/candidate"
	"snugbox.dev/snugbox/agent/internal/dashboard"
	"snugbox.dev/snugbox/agent/internal/plan"
	"snugbox.dev/snugbox/agent/internal/report"
	"snugbox.dev/snugbox/agent/internal/version"
)

type dashboardOptions struct {
	sample                  bool
	auditFile, proposalFile string
	port                    int
}

func newDashboard(e *env) *cobra.Command {
	var opt dashboardOptions
	cmd := &cobra.Command{Use: "dashboard", Short: "Open a loopback-only, read-only audit investigation", Args: cobra.NoArgs}
	cmd.Flags().BoolVar(&opt.sample, "sample", false, "explore the bundled demonstration without a watcher")
	cmd.Flags().StringVar(&opt.auditFile, "audit", "", "open a saved audit v1 JSON report")
	cmd.Flags().StringVar(&opt.proposalFile, "proposal", "", "inspect a frozen candidate using the local watcher")
	cmd.Flags().IntVar(&opt.port, "port", 0, "local port (0 selects an unused port)")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if opt.sample && (opt.auditFile != "" || opt.proposalFile != "") {
			return usageError(cmd, errors.New("choose a sample or local evidence files"))
		}
		ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(opt.port))
		if err != nil {
			return err
		}
		defer ln.Close()
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		key := hex.EncodeToString(b)
		address := ln.Addr().String()
		url := "http://" + address + "/"
		if !opt.sample {
			url += "#key=" + key
		}
		fmt.Fprintln(e.stdout, url)
		server := &http.Server{Handler: dashboardHandler(e, opt, address, key), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
		ctx, cancel := context.WithCancel(cmd.Context())
		defer cancel()
		go func() { <-ctx.Done(); _ = server.Close() }()
		err = server.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
	return cmd
}

func dashboardHandler(e *env, opt dashboardOptions, address, key string) http.Handler {
	api := http.NewServeMux()
	handle := func(path string, fn func(http.ResponseWriter, *http.Request) error) {
		api.HandleFunc("GET /api/"+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if err := fn(w, r); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
			}
		})
	}
	handle("audit", func(w http.ResponseWriter, r *http.Request) error {
		if opt.auditFile != "" {
			f, err := os.Open(opt.auditFile)
			if err != nil {
				return err
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Size() > 32<<20 {
				return errors.New("choose a regular audit JSON file under 32 MiB")
			}
			var audit json.RawMessage
			if err := json.NewDecoder(f).Decode(&audit); err != nil {
				return err
			}
			var header struct{ Schema string }
			if err := json.Unmarshal(audit, &header); err != nil || header.Schema != report.SchemaV1 {
				return errors.New("expected an audit v1 JSON report")
			}
			_, err = w.Write(audit)
			return err
		}
		res, err := e.watcher.Result(r.Context())
		if err != nil {
			return err
		}
		return report.JSON(w, res, version.Version)
	})
	handle("status", func(w http.ResponseWriter, r *http.Request) error {
		v, err := e.watcher.Status(r.Context())
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(v)
	})
	handle("changes", func(w http.ResponseWriter, r *http.Request) error {
		v, err := e.watcher.Changes(r.Context())
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(v)
	})
	handle("plans", func(w http.ResponseWriter, r *http.Request) error {
		if opt.auditFile != "" {
			return errors.New("this saved audit contains its listed plan options only")
		}
		res, err := e.watcher.Result(r.Context())
		if err != nil {
			return err
		}
		a := res.Advice
		c := a.Catalogue
		var rows []plan.Assessment
		for _, prov := range c.Providers {
			for _, p := range prov.Plans {
				rows = append(rows, c.Assess(p, res.Estimate.Snug, a.Box, a.Current, a.Withheld))
			}
		}
		return json.NewEncoder(w).Encode(rows)
	})
	handle("timeline", func(w http.ResponseWriter, r *http.Request) error {
		if opt.auditFile != "" {
			return errors.New("this saved audit does not contain a synchronized timeline")
		}
		q := r.URL.Query()
		win, err := historyWindow(q.Get("from"), q.Get("to"))
		if err != nil {
			return err
		}
		var at *time.Time
		if str := q.Get("at"); str != "" {
			t, err := time.Parse(time.RFC3339, str)
			if err != nil {
				return err
			}
			at = &t
		}
		v, err := e.watcher.Timeline(r.Context(), win, at)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(v)
	})
	for _, kind := range []string{"candidate", "report.md"} {
		handle(kind, func(w http.ResponseWriter, r *http.Request) error {
			if opt.proposalFile == "" {
				return errors.New("open a saved proposal with snugbox dashboard --proposal proposal.json")
			}
			p, err := loadProposal(opt.proposalFile)
			if err != nil {
				return err
			}
			v, err := checkCandidate(r.Context(), e, p, nil, nil)
			if err != nil {
				return err
			}
			if kind == "report.md" {
				w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
				return candidate.Markdown(w, v)
			}
			return json.NewEncoder(w).Encode(v)
		})
	}
	assets := http.FileServerFS(dashboard.Assets())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != address {
			http.Error(w, "invalid local host", http.StatusForbidden)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/mode.json" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"sample": opt.sample, "saved": opt.auditFile != ""})
			return
		}
		if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
			if opt.sample || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 {
				http.Error(w, "open the local address printed by snugbox dashboard", http.StatusForbidden)
				return
			}
			api.ServeHTTP(w, r)
			return
		}
		assets.ServeHTTP(w, r)
	})
}
