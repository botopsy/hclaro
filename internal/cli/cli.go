package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"hclaro/internal/api"
	"hclaro/internal/assist"
	"hclaro/internal/awsauth"
	"hclaro/internal/awscli"
	"hclaro/internal/awsvault"
	"hclaro/internal/azcli"
	"hclaro/internal/cost"
	"hclaro/internal/discovery"
	"hclaro/internal/engine"
	"hclaro/internal/extplan"
	"hclaro/internal/gcpcli"
	"hclaro/internal/gitctx"
	"hclaro/internal/history"
	"hclaro/internal/operations"
	"hclaro/internal/preflight"
	"hclaro/internal/profiles"
	"hclaro/internal/projects"
	"hclaro/internal/provcheck"
	"hclaro/internal/scanners"
	"hclaro/internal/security"
	"hclaro/internal/state"
	"hclaro/internal/ui"
	"hclaro/internal/update"
	"hclaro/internal/workspace"
)

type Options struct {
	Path, Engine       string
	Port               int
	NoBrowser, Version bool
	// Hub opens the Workspace Hub. PathSet records an explicit --path.
	Hub, PathSet bool
	// ReviewPlan opens a plan JSON made elsewhere for read-only review (M36-03). It needs no
	// project or engine and cannot be combined with --hub or --path.
	ReviewPlan string
	// ExportHistory writes the redacted operation history to a new file and exits.
	ExportHistory string
	// StrictLocal refuses features that send data to a third-party service; today that is
	// cost estimation (M17) and headless AI requests (AI-01.04).
	StrictLocal bool
	// NoUpdateCheck turns off the release lookup that powers the update notice (M35). It is
	// also off under StrictLocal and when HCLARO_NO_UPDATE_CHECK is set to 1.
	NoUpdateCheck bool
	// HubExecution turns on plans and applies in Hub workspaces (ADR M24.03, M24.04–.06). On by
	// default since OD-11 (2026-11-16); --no-hub-execution turns it off. Qualified with real
	// engines for the local backend only (support-matrix HUB-02 to HUB-17).
	HubExecution bool
	// ClaudePath is the Claude Code executable for headless AI requests (AI-01.04). It is set
	// only by this flag, never from the browser (OD-AI-3); empty looks up claude on PATH.
	ClaudePath string
	// CodexPath is the OpenAI Codex executable, set the same way (AI-01.14).
	CodexPath string
	// TFLintPath, TrivyPath and CheckovPath override the scanner executables (M36-06).
	TFLintPath, TrivyPath, CheckovPath string
	// CI is set for `hclaro ci` (M37-01); the other fields are then unused.
	CI *CIOptions
}

// hiddenFlags are accepted but not listed in --help.
var hiddenFlags = map[string]bool{"experimental-hub-execution": true}

// noOp is a boolean flag that is accepted and changes nothing (the old opt-in, kept for scripts).
type noOp struct{}

func (noOp) String() string   { return "false" }
func (noOp) Set(string) error { return nil }
func (noOp) IsBoolFlag() bool { return true }

func Parse(args []string, output io.Writer) (Options, error) {
	o := Options{}
	if len(args) > 0 && args[0] == "ci" {
		ci, err := ParseCI(args[1:], output)
		if err != nil {
			return o, err
		}
		o.CI = &ci
		return o, nil
	}
	flags := flag.NewFlagSet("hclaro", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&o.Path, "path", ".", "Terraform/OpenTofu project directory")
	flags.StringVar(&o.Engine, "engine", "", "Engine: terraform or tofu (default: Terraform first)")
	flags.IntVar(&o.Port, "port", 0, "Loopback port (default: available port)")
	flags.BoolVar(&o.NoBrowser, "no-browser", false, "Print URL without opening a browser")
	flags.BoolVar(&o.Version, "version", false, "Print version and exit")
	flags.BoolVar(&o.Hub, "hub", false, "Open the Workspace Hub; the current directory is not read unless --path is given")
	flags.BoolVar(&o.StrictLocal, "strict-local", false, "Strict local-only mode: disable features that send data to third-party services (cost estimation, AI requests sent by Hclaro)")
	flags.StringVar(&o.ClaudePath, "claude-path", "", "Claude Code executable for AI requests sent from the UI (default: claude on PATH)")
	flags.StringVar(&o.CodexPath, "codex-path", "", "OpenAI Codex executable for AI requests sent from the UI (default: codex on PATH)")
	flags.StringVar(&o.TFLintPath, "tflint-path", "", "tflint executable for the Tools page (default: tflint on PATH)")
	flags.StringVar(&o.TrivyPath, "trivy-path", "", "Trivy executable for the Tools page (default: trivy on PATH)")
	flags.StringVar(&o.CheckovPath, "checkov-path", "", "Checkov executable for the Tools page (default: checkov on PATH)")
	flags.StringVar(&o.ReviewPlan, "review-plan", "", "Open the output of `show -json <planfile>` made elsewhere for read-only review; no project or engine is needed and nothing can be applied")
	flags.StringVar(&o.ExportHistory, "export-history", "", "Write the redacted operation history to a new .json or .md `file` and exit")
	flags.BoolVar(&o.NoUpdateCheck, "no-update-check", false, "Do not look up whether a newer Hclaro release exists (one request to api.github.com, no user data); also HCLARO_NO_UPDATE_CHECK=1")
	noHubExecution := flags.Bool("no-hub-execution", false, "Keep Hub workspaces read-only: no plans, applies or imports outside the launch project")
	flags.Var(noOp{}, "experimental-hub-execution", "Former opt-in for Hub execution; now the default (ignored)")
	flags.Usage = func() {
		fmt.Fprintln(output, "Hclaro — local Terraform & OpenTofu explorer\n\nUsage: hclaro [flags]\n\nRun inside a Terraform/OpenTofu root to open it; elsewhere, or with --hub, the Workspace\nHub opens with your registered projects.")
		visible := flag.NewFlagSet("hclaro", flag.ContinueOnError)
		visible.SetOutput(output)
		flags.VisitAll(func(f *flag.Flag) {
			if hiddenFlags[f.Name] {
				return
			}
			visible.Var(f.Value, f.Name, f.Usage)
			visible.Lookup(f.Name).DefValue = f.DefValue
		})
		visible.PrintDefaults()
		fmt.Fprintln(output, "\nLaunch is read-only: no init, plan or refresh runs automatically. Plans run only when\nrequested in the UI. A plan is applied only from its reviewed saved file, after explicit\nconfirmation in the UI, and only for locally executed backends.\nExit codes: 0 success, 1 startup failure, 2 invalid arguments.")
	}
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	o.HubExecution = !*noHubExecution
	o.NoUpdateCheck = o.NoUpdateCheck || os.Getenv("HCLARO_NO_UPDATE_CHECK") == "1"
	explicitHub := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "path" {
			o.PathSet = true
		}
		explicitHub = explicitHub || f.Name == "hub"
	})
	if o.ReviewPlan != "" {
		if explicitHub || o.PathSet {
			return o, errors.New("--review-plan cannot be combined with --hub or --path")
		}
		if o.ExportHistory != "" {
			return o, errors.New("--review-plan cannot be combined with --export-history")
		}
		// A reviewed plan is not tied to a project; the current directory is not read.
		o.Hub = true
	}
	for name, p := range map[string]*string{"claude-path": &o.ClaudePath, "codex-path": &o.CodexPath, "tflint-path": &o.TFLintPath, "trivy-path": &o.TrivyPath, "checkov-path": &o.CheckovPath} {
		if *p != "" {
			abs, err := filepath.Abs(*p)
			if err != nil {
				return o, errors.New("invalid --" + name)
			}
			*p = abs
		}
	}
	if flags.NArg() > 0 {
		return o, errors.New("unexpected positional argument; use --path")
	}
	if o.Port < 0 || o.Port > 65535 {
		return o, errors.New("port must be between 0 and 65535")
	}
	if o.Engine != "" && o.Engine != "terraform" && o.Engine != "tofu" {
		return o, errors.New("engine must be terraform or tofu")
	}
	if o.ExportHistory != "" {
		if _, err := history.ExportFormat(o.ExportHistory); err != nil {
			return o, err
		}
	}
	return o, nil
}

// openReviewPlan reads the file named by --review-plan into the in-memory store. The file is
// read once, never copied, and refused when it is not a regular file or is over the limit.
func openReviewPlan(store *extplan.Store, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("--review-plan: %w", errors.Unwrap(err))
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("--review-plan: not a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, state.MaxBytes+1))
	if err != nil {
		return "", errors.New("--review-plan: the file could not be read")
	}
	rec, err := store.Add(filepath.Base(path), raw)
	if err != nil {
		return "", fmt.Errorf("--review-plan: %w", err)
	}
	return rec.ID, nil
}

// ExportHistory writes the redacted history in the configuration directory to path. It
// starts no server and reads no project.
func ExportHistory(path string, output io.Writer, version string) error {
	dir, err := configDir()
	if err != nil {
		return errors.New("the per-user configuration directory is unavailable")
	}
	store := history.Open(dir, time.Now(), history.Sources{})
	defer store.Close()
	status, notice, _ := store.Status()
	if notice != "" {
		fmt.Fprintln(output, "Operation history:", notice)
	}
	if status == history.Unavailable || status == history.ReadOnly {
		return errors.New("operation history cannot be exported")
	}
	entries := store.List(history.Filter{})
	report := history.NewReport(entries, history.Filter{}, version, time.Now())
	if err := history.WriteExport(path, report); err != nil {
		return err
	}
	fmt.Fprintf(output, "Wrote %d operation(s) to %s. Log excerpts are not exported; values that looked like secrets were withheld when recorded.\n", len(report.Entries), path)
	return nil
}

// sessionDeps are what the launch project's manager and every Hub execution scope,
// initialization, workspace command and tool share.
func sessionDeps(output io.Writer, recorder operations.Recorder, authEpoch func(projectID, profileID string) uint64) operations.Deps {
	return operations.Deps{
		Terminal: output,
		Recorder: recorder,
		// Git context (M15): read-only Git commands with fixed argv, source fingerprints of
		// plans and validated editor links. One service, so file IDs match across routes.
		Git: gitctx.New(),
		// Apply preflight: Git status is read with a fixed argv; the AWS caller identity probe
		// runs only when the user asks for it in the preflight dialog.
		GitProbe: func(ctx context.Context, root string) preflight.GitResult {
			return preflight.GitStatus(ctx, root, gitctx.Exec{}.Run)
		},
		IdentityProbe: awscli.AWSIdentity,
		AuthEpoch:     authEpoch,
		// Imports of objects already recorded in state under a catalogue ID are refused.
		StateIDs: discovery.StateIDs,
	}
}

// configDir is the per-user Hclaro configuration directory, shared by the Hub registry,
// execution profiles, history, cost records and AI settings. HCLARO_CONFIG_DIR overrides it,
// which keeps tests and demos away from the real files.
func configDir() (string, error) {
	if dir := os.Getenv("HCLARO_CONFIG_DIR"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("HCLARO_CONFIG_DIR must be an absolute path")
		}
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "hclaro"), nil
}

func Run(ctx context.Context, o Options, output io.Writer, version string) error {
	if o.ExportHistory != "" {
		return ExportHistory(o.ExportHistory, output, version)
	}
	// The aws-vault marker is Hclaro's own and is set only for children of an execution
	// profile that selects aws-vault; an inherited one must never select a vault profile.
	_ = os.Unsetenv(awsvault.Marker)
	external := extplan.New()
	reviewID := ""
	if o.ReviewPlan != "" {
		id, err := openReviewPlan(external, o.ReviewPlan)
		if err != nil {
			return err
		}
		reviewID = id
	}
	// Without --hub, the current directory (or --path) is the launch project, as before.
	// Outside a project, an implicit current directory falls back to the Hub; an explicit
	// --path that is not a project still fails.
	root := ""
	if !o.Hub || o.PathSet {
		r, err := workspace.Root(o.Path)
		switch {
		case err == nil:
			root = r
		case o.PathSet:
			return err
		default:
			fmt.Fprintln(output, "No Terraform/OpenTofu project in the current directory; opening the Workspace Hub.")
		}
	}
	store := workspace.NoProject()
	var adapter engine.Adapter
	var planner engine.Planner
	var launchCLI *engine.CLI
	engineName := o.Engine
	if root != "" {
		store = workspace.New(workspace.Inspect(root))
		if cli, detectErr := engine.Detect(root, o.Engine); detectErr == nil {
			adapter, planner, launchCLI = cli, cli, cli
			engineName = cli.Name
		}
	}
	registry := projects.Unavailable("The per-user configuration directory is unavailable, so projects cannot be registered.")
	executionProfiles := profiles.Disabled("The per-user configuration directory is unavailable, so execution profiles cannot be saved.")
	operationHistory := history.Disabled("The per-user configuration directory is unavailable, so operation history is not kept.")
	dir, dirErr := configDir()
	if dirErr == nil {
		registry = projects.Open(dir, time.Now())
		executionProfiles = profiles.Open(dir, time.Now())
		// Entries name projects by their Hub ID and alias; the commit checked out in the root
		// is read from the repository files when an operation starts.
		operationHistory = history.Open(dir, time.Now(), history.Sources{Git: history.ReadGit, Project: registry.Identify})
	}
	// Runs after shutdown has waited for operations, so no running entry is left behind live.
	defer operationHistory.Close()
	if _, notice, _ := operationHistory.Status(); notice != "" {
		fmt.Fprintln(output, "Operation history:", notice)
	}
	if _, notice, _ := registry.Status(); notice != "" {
		fmt.Fprintln(output, "Workspace Hub:", notice)
	}
	if _, notice := executionProfiles.Status(); notice != "" {
		fmt.Fprintln(output, "Execution profiles:", notice)
	}
	hub := projects.NewHub(registry, root)
	hub.Profiles = executionProfiles
	// With --no-hub-execution every scoped route answers scoped_execution_disabled and Hub
	// workspaces stay read-only.
	hub.ScopedExecution = o.HubExecution
	if o.HubExecution {
		fmt.Fprintln(output, "Hub execution: plans and applies are available in Hub workspaces (turn off with --no-hub-execution). Qualified with real engines for the local backend only; applies still need a reviewed saved plan and your confirmation.")
	} else {
		fmt.Fprintln(output, "Hub execution: off (--no-hub-execution); Hub workspaces are read-only.")
	}
	// Everything started below is closed once, in reverse order, when Hclaro stops.
	var closers []func()
	closeAll := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
		closers = nil
	}
	defer closeAll()
	closers = append(closers, hub.Close)
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(o.Port)))
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return errors.New("loopback TCP is denied by this environment; Hclaro requires permission to listen on 127.0.0.1")
		}
		return errors.New("unable to bind loopback port; choose another --port")
	}
	defer listener.Close()
	token, err := security.Token()
	if err != nil {
		return errors.New("unable to create secure session")
	}
	csrf, err := security.Token()
	if err != nil {
		return errors.New("unable to create secure session")
	}
	host := listener.Addr().String()
	// The browser opener gets a one-time nonce, not the token: its argv may be visible to
	// other local users. The terminal keeps the full URL.
	boot, err := security.NewBootstrap()
	if err != nil {
		return errors.New("unable to create secure session")
	}
	boot.OnReuse = func() {
		fmt.Fprintln(output, "Warning: the browser launch link was used more than once. Another process on this computer may have this session. Stop Hclaro (Ctrl+C) and start it again.")
	}
	// AWS authentication (M20): STS checks and AWS CLI sign-ins only on explicit request.
	hub.Auth = awsauth.New()
	closers = append(closers, func() { hub.Auth.Close(5 * time.Second) })
	// Hub initialization and the launch project's plans share one claim per project root
	// (the Hub's Locks, kept by Use).
	hub.Use(sessionDeps(output, operationHistory, hub.Auth.Epoch))
	services := &api.Services{
		History:  operationHistory,
		External: external,
		// AWS discovery (M16): allowlisted read-only AWS CLI calls, only on explicit request.
		Discovery: newDiscovery(),
		// Cost estimation (M17): off until the user opts in after the disclosure; never in
		// strict local-only mode. Only sanitized aggregates are saved in the config folder.
		Cost:      cost.New(cost.Exec{}, o.StrictLocal),
		Bootstrap: boot,
		// Console links (M36-05): hidden under strict local-only mode, one simple rule.
		ConsoleLinks: !o.StrictLocal,
		// Provider version checks (M36-04): opt-in per click, off under strict local-only mode.
		ProviderChecks: &provcheck.Service{Strict: o.StrictLocal},
		// AI assistance (AI-01.03, AI-01.04, AI-01.14): on by default unless turned off in Settings
		// (saved in ai.json); being on starts no assistant and shares nothing without a click (assistants
		// are detected only on request). Codex runs only on macOS behind its gates and local self-check
		// (assist/codex.go). Packages and replies stay in
		// memory unless the user saves a conversation. Strict local-only mode keeps handoff and never
		// runs an assistant (OD-AI-4). History keeps request metadata only.
		Assist: assist.NewSession(o.StrictLocal, &assist.CLI{Adapter: assist.Claude, Path: o.ClaudePath}, assist.NewCodexCLI(o.CodexPath)),
	}
	if !o.NoUpdateCheck && !o.StrictLocal {
		services.Update = &update.Checker{Current: version}
	}
	hub.Discovery = services.Discovery
	hub.Scanners = &scanners.Runner{Paths: map[string]string{scanners.TFLint: o.TFLintPath, scanners.Trivy: o.TrivyPath, scanners.Checkov: o.CheckovPath}}
	closers = append(closers, func() { services.Discovery.Close(5 * time.Second) })
	cost.SweepStale("", time.Now())
	closers = append(closers, func() { services.Cost.Close(5 * time.Second) })
	services.Assist.Record = func(r assist.RunRecord) { operationHistory.Record(r.Event()) }
	services.Assist.RecordChange = func(r assist.ChangeRecord) { operationHistory.Record(r.Event()) }
	if dirErr == nil {
		services.Cost.Store = cost.OpenStore(dir)
		// Saved conversations (AI-01.11): opt-in per conversation, in the configuration folder;
		// expired ones are deleted now.
		services.Assist.UsePrefs(dir)
		services.ProviderChecks.UsePrefs(dir)
		services.Assist.Store = assist.OpenStore(dir, time.Now())
	}
	// A closed, reloaded or evicted Hub context takes its AI packages and conversations with it.
	hub.ContextClosed = services.Assist.DropScope
	closers = append(closers, services.Assist.Close)
	// Built last, so it is closed first: a running plan, apply or init is interrupted and its
	// private temp files removed before the other services stop.
	manager := operations.New(store, planner, root, hub.Deps)
	closers = append(closers, func() { manager.Close(20 * time.Second) })
	// Execution profiles of the launch project bind a plan to a profile's environment; the
	// launch adapter itself is never changed.
	manager.Binder = hub.LaunchBinder()
	if launchCLI != nil {
		manager.Bind = func(environ []string, ws string) engine.Planner { return launchCLI.WithEnvironment(environ, ws) }
	}
	// A saved plan can hold secrets; remove any left by an earlier Hclaro that was killed.
	if n := manager.SweepStale(time.Now()); n > 0 {
		fmt.Fprintf(output, "Deleted %d saved plan%s left by an earlier session that did not stop cleanly.\n", n, map[bool]string{true: "", false: "s"}[n == 1])
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// After an apply, state is re-read so the explorer shows what the engine recorded.
	manager.Reload = func(ctx context.Context) { store.Load(ctx, adapter, engineName, nil) }
	if root != "" {
		// "Read again" and a Hub init of this folder inspect it again before reading state.
		manager.Reinspect = func() workspace.Info { return workspace.Inspect(root) }
		hub.LaunchChanged = func() { _ = manager.Reread() }
	}
	// Request contexts derive from runCtx so event streams end promptly on shutdown.
	// WriteTimeout covers short handlers only: SSE responses extend their own write deadline per
	// event, and handlers that run engines or probes extend it past their own bound (withDeadline).
	server := &http.Server{Handler: api.Handler(store, manager, hub, services, ui.Assets(), host, token, csrf, version), BaseContext: func(net.Listener) context.Context { return runCtx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	loaded := make(chan struct{})
	// The startup read holds a shared claim, taken before the server accepts requests, so a
	// Hub init or workspace command waits for it.
	readRelease := func() {}
	if root != "" {
		if release, ok := hub.Locks.AcquireShared(root); ok {
			readRelease = release
		}
	}
	go func() {
		defer close(loaded)
		if root != "" {
			store.Load(runCtx, adapter, engineName, nil)
		}
		readRelease()
		// A startup read blocked by another process's state lock is read again (bounded).
		manager.RetryLockedRead()
	}()
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	page := "/"
	reading := "Reading recorded state; the CLI may contact the configured backend."
	if root == "" || o.Hub {
		page = "/projects"
	}
	if reviewID != "" {
		page = "/plans/external/" + reviewID
	}
	url := "http://" + host + page + "#session=" + token
	if root == "" {
		reading = "Workspace Hub: nothing is read until you open a project."
	}
	fmt.Fprintf(output, "Hclaro %s · local Terraform & OpenTofu workspace\n%s\nOpen this private session URL:\n%s\nPress Ctrl+C to stop.\n", version, reading, url)
	if !o.NoBrowser {
		go func() {
			browserCtx, done := context.WithTimeout(runCtx, 5*time.Second)
			defer done()
			if gitctx.OpenURL(browserCtx, "http://"+host+page+"#boot="+boot.Nonce()) != nil {
				fmt.Fprintln(output, "Browser did not open. Use the private session URL above.")
			}
		}()
	}
	var serveErr error
	select {
	case <-ctx.Done():
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = errors.New("local HTTP server stopped unexpectedly")
		}
	}
	if manager.Applying() || hub.Applying() {
		fmt.Fprintf(output, "An apply is running. Hclaro interrupts it once and waits up to %s for the engine to finish writing state.\nDo not force-quit Hclaro: the engine writes to Hclaro and could be stopped mid-apply.\n", engine.ApplyGracePeriod)
	}
	cancel()
	// Request contexts derive from runCtx, so handlers return promptly; the services they use
	// are closed only once no request can reach them.
	shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	_ = server.Shutdown(shutdownCtx)
	closeAll()
	select {
	case <-loaded:
	case <-shutdownCtx.Done():
	}
	return serveErr
}

// newDiscovery is the discovery service with its allowlisted read-only CLIs: aws, gcloud and az.
func newDiscovery() *discovery.Service {
	s := discovery.New(awscli.Exec{})
	s.AddProvider(discovery.GCP(gcpcli.Exec{}))
	s.AddProvider(discovery.Azure(azcli.Exec{}))
	return s
}
