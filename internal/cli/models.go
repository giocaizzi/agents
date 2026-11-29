package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/giocaizzi/agents/internal/catalog"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

const (
	arenaDataset  = "lmarena-ai/leaderboard-dataset"
	arenaPageSize = 100
	fetchAttempts = 3
	fetchLimit    = 64 << 20 // bytes read from one response
	fetchInFlight = 4
	helpCmd       = "help"
)

// endpoints are the data sources of models sync; tests point them at httptest.
type endpoints struct {
	modelsDev string
	arenaRows string
	epoch     string
	backoff   []time.Duration // waits before attempt 2 and 3
}

func defaultEndpoints() endpoints {
	return endpoints{
		modelsDev: "https://models.dev/api.json",
		arenaRows: "https://datasets-server.huggingface.co/rows",
		epoch:     "https://epoch.ai/data/benchmark_data.zip",
		backoff:   []time.Duration{2 * time.Second, 8 * time.Second},
	}
}

type modelsOpts struct {
	file string           // -file: the models.json to use instead of the cache one
	cfg  *config.Resolved // the resolved configuration; loaded from the environment when nil
	json bool             // -json: print one JSON document instead of the screen
}

// modelsFile is the model catalog file in the cache dir.
const modelsFile = "models.json"

func (d Deps) runModels(ctx context.Context, args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == helpFlag) {
		return d.explicitHelp(ctx, []string{"models"})
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "sync":
			return d.runModelsSync(ctx, args[1:])
		case commandTiers:
			return d.runModelsTiers(ctx, args[1:])
		case commandShow:
			return d.runModelsConfig(ctx, args[1:])
		case commandList:
			return d.runModelsList(commandModels+" "+commandList, args[1:])
		case helpCmd:
			return d.explicitHelp(ctx, append([]string{"models"}, args[1:]...))
		default:
			return d.usageFail("models", fmt.Errorf("unknown subcommand: %s", args[0]), "models", nil)
		}
	}
	return d.runModelsList(commandModels, args)
}

func (d Deps) modelsFail(cmd, format string, a ...any) int {
	return d.fail(cmd, fmt.Errorf(format, a...))
}

func (d Deps) flagFail(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

// loadCatalog reads models.json (explicit, else <cache dir>/models.json) and,
// when validate is set, validates it. A missing default file with catalog
// providers in the config gives a catalog built from the config, to be written
// by models sync. Sync skips validation: it is what fills models and tiers.
func (d Deps) loadCatalog(r *config.Resolved, explicit string, validate bool) (catalog.Catalog, string, error) {
	path := filepath.Join(r.Dirs.Cache, modelsFile)
	if explicit != "" {
		path = filepath.Clean(explicit)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && explicit == "" {
		if len(r.Config.Models.Catalog.Providers) == 0 {
			return catalog.Catalog{}, "", fmt.Errorf("%s not found: set models.catalog.providers, then run agents models sync", path)
		}
		return catalogFromConfig(r.Config.Models.Catalog), path, nil
	}
	if err != nil {
		return catalog.Catalog{}, "", fmt.Errorf("read %s: %w", path, err)
	}
	c, err := catalog.Parse(data)
	if err != nil {
		return catalog.Catalog{}, "", fmt.Errorf("parse %s: %w", path, err)
	}
	overlayCatalogConfig(&c, r.Config.Models.Catalog)
	if !validate {
		return c, path, nil
	}
	if err := c.Validate(); err != nil {
		return catalog.Catalog{}, "", fmt.Errorf("%s:\n%w", path, err)
	}
	return c, path, nil
}

func catalogFromConfig(cc config.Catalog) catalog.Catalog {
	since := cc.Since
	if since == "" {
		since = "2026-01-01"
	}
	return catalog.Catalog{
		Schema:    catalog.Schema,
		Since:     since,
		Providers: cc.Providers,
		Pin:       cc.Pins,
		Ignore:    cc.Ignore,
		Aliases:   catalog.Aliases{Arena: cc.Aliases["arena"], Epoch: cc.Aliases["epoch"]},
		Tiers:     make(map[string][]string),
		Models:    make(map[string]catalog.Model),
	}
}

// overlayCatalogConfig applies the config's catalog preferences over the ones
// stored in models.json.
func overlayCatalogConfig(c *catalog.Catalog, cc config.Catalog) {
	if len(cc.Providers) > 0 {
		c.Providers = cc.Providers
	}
	if cc.Since != "" {
		c.Since = cc.Since
	}
	if len(cc.Pins) > 0 {
		if c.Pin == nil {
			c.Pin = make(map[string]string)
		}
		maps.Copy(c.Pin, cc.Pins)
	}
	if len(cc.Ignore) > 0 {
		c.Ignore = cc.Ignore
	}
	overlayAliases(&c.Aliases, cc.Aliases)
}

func overlayAliases(a *catalog.Aliases, aliases map[string]map[string]string) {
	if arena := aliases["arena"]; len(arena) > 0 {
		if a.Arena == nil {
			a.Arena = make(map[string]string)
		}
		maps.Copy(a.Arena, arena)
	}
	if epoch := aliases["epoch"]; len(epoch) > 0 {
		if a.Epoch == nil {
			a.Epoch = make(map[string]string)
		}
		maps.Copy(a.Epoch, epoch)
	}
}

func (d Deps) runModelsList(name string, args []string) int {
	fs := d.newFlags(name)
	file := fs.String("file", "", "path to models.json")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(&configFlags{})
	if err != nil {
		return d.modelsFail(name, "%v", err)
	}
	c, _, err := d.loadCatalog(r, *file, true)
	if err != nil {
		return d.modelsFail(name, "%v", err)
	}
	if *asJSON {
		if err := writeJSON(d.Stdout, buildModelsView(c)); err != nil {
			return d.modelsFail(name, "%v", err)
		}
		return 0
	}
	catalog.WriteTerminal(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), c)
	return 0
}

// modelsView is the -json document of agents models.
type modelsView struct {
	SyncedAt string         `json:"synced_at"`
	Tiers    []tierView     `json:"tiers"`
	Untiered []untieredView `json:"untiered"`
}

type tierView struct {
	Name   string      `json:"name"`
	Models []modelView `json:"models"`
}

// modelView is one model; Rank holds 0 for a board the model is not ranked on.
type modelView struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Provider string     `json:"provider"`
	Rank     rankView   `json:"rank"`
	Price    *priceView `json:"price,omitempty"`
}

type rankView struct {
	Text int `json:"text"`
	Code int `json:"code"`
}

// priceView is the first-party API price in $ per million tokens; the cache
// prices are 0 when the provider lists none.
type priceView struct {
	In         float64 `json:"in"`
	Out        float64 `json:"out"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

type untieredView struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

func buildModelsView(c catalog.Catalog) modelsView {
	v := modelsView{SyncedAt: c.SyncedAt, Tiers: []tierView{}, Untiered: []untieredView{}}
	for _, tier := range catalog.Tiers() {
		tv := tierView{Name: tier, Models: []modelView{}}
		for _, id := range c.Tiers[tier] {
			m := c.Models[id]
			mv := modelView{
				ID: id, Name: cmp.Or(m.Name, id), Provider: m.Provider,
				Rank: rankView{Text: m.Arena["text"].Rank, Code: m.Arena["coding"].Rank},
			}
			if m.API != nil {
				mv.Price = &priceView{In: m.API.In, Out: m.API.Out, CacheRead: m.API.CacheRead, CacheWrite: m.API.CacheWrite}
			}
			tv.Models = append(tv.Models, mv)
		}
		v.Tiers = append(v.Tiers, tv)
	}
	v.Untiered = untieredViews(c, c.Untiered())
	return v
}

func untieredViews(c catalog.Catalog, ids []string) []untieredView {
	out := make([]untieredView, 0, len(ids))
	for _, id := range ids {
		out = append(out, untieredView{ID: id, Reason: catalog.UntieredReason(c.Models[id])})
	}
	return out
}

func (d Deps) runModelsSync(ctx context.Context, args []string) int {
	fs := d.newFlags("models sync")
	file := fs.String("file", "", "path to models.json")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	return d.syncModels(ctx, modelsOpts{file: *file, json: *asJSON}, defaultEndpoints(), time.Now)
}

// syncModels fetches every source, then writes models.json; any failure before
// the write leaves the existing file untouched.
func (d Deps) syncModels(ctx context.Context, opts modelsOpts, ep endpoints, now func() time.Time) int {
	r := opts.cfg
	if r == nil {
		var err error
		if r, err = d.loadConfig(&configFlags{}); err != nil {
			return d.modelsFail("models sync", "%v", err)
		}
	}
	c, path, err := d.loadCatalog(r, opts.file, false)
	if err != nil {
		return d.modelsFail("models sync", "%v", err)
	}
	if c.Schema != catalog.Schema {
		return d.modelsFail("models sync", "%s: schema %d, want %d", path, c.Schema, catalog.Schema)
	}

	f := fetcher{client: &http.Client{Timeout: 60 * time.Second}, backoff: ep.backoff}
	src := catalog.Sources{Today: now().Format("2006-01-02")}

	if src.ModelsDev, err = f.modelsDev(ctx, ep, c.Providers); err != nil {
		return d.modelsFail("models sync", "%v", err)
	}
	if src.Arena, err = f.arena(ctx, ep); err != nil {
		return d.modelsFail("models sync", "%v", err)
	}
	if src.Epoch, err = f.epoch(ctx, ep); err != nil {
		return d.modelsFail("models sync", "%v", err)
	}

	next, rep := catalog.Apply(c, src)
	if len(rep.Missing) > 0 {
		return d.modelsFail("models sync", "pinned models with no data: %s (fix the pin id in models.json)", strings.Join(rep.Missing, ", "))
	}
	if err = next.Validate(); err != nil {
		return d.modelsFail("models sync", "%v", err)
	}
	jsonData, err := catalog.Marshal(next)
	if err != nil {
		return d.modelsFail("models sync", "%v", err)
	}
	if err = writeFilesAtomic([]fileWrite{{path, jsonData}}); err != nil {
		return d.modelsFail("models sync", "%v", err)
	}

	if opts.json {
		view := syncView{
			Models:   len(next.Models),
			Arena:    next.Sources.Arena.PublishDate,
			Untiered: untieredViews(next, rep.Untiered),
			Stale:    nonNil(rep.Stale),
		}
		if err := writeJSON(d.Stdout, view); err != nil {
			return d.modelsFail("models sync", "%v", err)
		}
		return 0
	}
	d.printSync(next, rep)
	return 0
}

// syncView is the -json document of agents models sync.
type syncView struct {
	Models   int            `json:"models"`
	Arena    string         `json:"arena"`
	Untiered []untieredView `json:"untiered"`
	Stale    []string       `json:"stale"`
}

// printSync writes the sync result: the summary, then the warnings.
func (d Deps) printSync(next catalog.Catalog, rep catalog.Report) {
	st := term.NewStyle(d.Stdout, d.Getenv)
	st.Heading(d.Stdout, "models sync", "", "")
	fmt.Fprintf(d.Stdout, "  %s synced %d models · arena %s %s\n", st.Glyph(term.OK),
		len(next.Models), next.Sources.Arena.Board, next.Sources.Arena.PublishDate)
	if len(rep.Untiered)+len(rep.Stale)+len(rep.Unmatched) == 0 {
		return
	}
	fmt.Fprintln(d.Stdout)
	st.Section(d.Stdout, "Warnings")
	warn := func(msg string) { fmt.Fprintf(d.Stdout, "    %s %s\n", st.Glyph(term.Warn), msg) }
	for _, id := range rep.Untiered {
		warn(fmt.Sprintf("untiered: %s (%s): %s", id, next.Models[id].Name, catalog.UntieredReason(next.Models[id])))
	}
	for _, id := range rep.Stale {
		warn(fmt.Sprintf("stale: %s (no provider lists it; kept)", id))
	}
	if len(rep.Unmatched) > 0 {
		warn(fmt.Sprintf("unmatched source names: %s%s%s", st.D, strings.Join(rep.Unmatched, ", "), st.O))
	}
}

type fileWrite struct {
	path string
	data []byte
}

// writeFilesAtomic stages every file as a temp file next to its target, then
// renames them all, so a failure while staging leaves every target untouched.
func writeFilesAtomic(files []fileWrite) error {
	staged := make([]string, 0, len(files))
	defer func() {
		for _, tmp := range staged {
			_ = os.Remove(tmp) // already gone after a successful rename
		}
	}()
	for _, f := range files {
		dir := filepath.Dir(f.path)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
		tmp, err := os.CreateTemp(dir, "."+filepath.Base(f.path)+".*")
		if err != nil {
			return fmt.Errorf("stage %s: %w", f.path, err)
		}
		staged = append(staged, tmp.Name())
		// Keep the target's mode; a new file gets the repo's usual 0644, not CreateTemp's 0600.
		mode := os.FileMode(0o644)
		if fi, err := os.Stat(f.path); err == nil {
			mode = fi.Mode().Perm()
		}
		merr := tmp.Chmod(mode)
		_, werr := tmp.Write(f.data)
		cerr := tmp.Close()
		if err := errors.Join(merr, werr, cerr); err != nil {
			return fmt.Errorf("stage %s: %w", f.path, err)
		}
	}
	for i, f := range files {
		if err := os.Rename(staged[i], f.path); err != nil {
			return fmt.Errorf("write %s: %w", f.path, err)
		}
	}
	return nil
}

// fetcher does the HTTP work of a sync.
type fetcher struct {
	client  *http.Client
	backoff []time.Duration
}

func (f fetcher) modelsDev(ctx context.Context, ep endpoints, providers []string) ([]catalog.ProviderModel, error) {
	body, err := f.get(ctx, ep.modelsDev)
	if err != nil {
		return nil, err
	}
	rows, err := catalog.ParseModelsDev(body, providers)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", ep.modelsDev, err)
	}
	return rows, nil
}

func (f fetcher) epoch(ctx context.Context, ep endpoints) ([]catalog.EpochRow, error) {
	body, err := f.get(ctx, ep.epoch)
	if err != nil {
		return nil, err
	}
	rows, err := catalog.ParseEpoch(body)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", ep.epoch, err)
	}
	return rows, nil
}

func arenaURL(base, board string, offset int) string {
	q := url.Values{}
	q.Set("dataset", arenaDataset)
	q.Set("config", board)
	q.Set("split", "latest")
	q.Set("offset", strconv.Itoa(offset))
	q.Set("length", strconv.Itoa(arenaPageSize))
	return base + "?" + q.Encode()
}

// arena fetches every page of the text, webdev and agent boards, at most
// fetchInFlight requests at a time, and returns rows in board then offset order.
func (f fetcher) arena(ctx context.Context, ep endpoints) ([]catalog.ArenaRow, error) {
	boards := []string{catalog.ArenaBoard, "webdev", "agent"}
	pages := make([][][]catalog.ArenaRow, len(boards))
	totals := make([]int, len(boards))

	fetchPage := func(ctx context.Context, b, page int) error {
		body, err := f.get(ctx, arenaURL(ep.arenaRows, boards[b], page*arenaPageSize))
		if err != nil {
			return err
		}
		rows, total, err := catalog.ParseArenaPage(boards[b], body)
		if err != nil {
			return fmt.Errorf("parse arena %s page %d: %w", boards[b], page, err)
		}
		pages[b][page] = rows
		if page == 0 {
			totals[b] = total
		}
		return nil
	}

	// Page 0 of every board first: it carries the row total.
	for b := range boards {
		pages[b] = make([][]catalog.ArenaRow, 1)
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(fetchInFlight)
	for b := range boards {
		g.Go(func() error { return fetchPage(gctx, b, 0) })
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}

	g, gctx = errgroup.WithContext(ctx)
	g.SetLimit(fetchInFlight)
	for b := range boards {
		n := (totals[b] + arenaPageSize - 1) / arenaPageSize
		if n > 1 {
			pages[b] = append(pages[b], make([][]catalog.ArenaRow, n-1)...)
		}
		for page := 1; page < n; page++ {
			g.Go(func() error { return fetchPage(gctx, b, page) })
		}
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}

	var out []catalog.ArenaRow
	for _, board := range pages {
		for _, rows := range board {
			out = append(out, rows...)
		}
	}
	return out, nil
}

// get fetches rawURL with up to fetchAttempts tries, waiting f.backoff between them.
func (f fetcher) get(ctx context.Context, rawURL string) ([]byte, error) {
	var err error
	for attempt := range fetchAttempts {
		if attempt > 0 {
			var wait time.Duration
			if attempt-1 < len(f.backoff) {
				wait = f.backoff[attempt-1]
			}
			if se, ok := errors.AsType[*statusError](err); ok {
				wait = max(wait, se.retryAfter)
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return nil, fmt.Errorf("get %s: %w", rawURL, ctx.Err())
			case <-t.C:
			}
		}
		var body []byte
		if body, err = f.getOnce(ctx, rawURL); err == nil {
			return body, nil
		}
		if ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, err
}

func (f fetcher) getOnce(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", rawURL, err)
	}
	req.Header.Set("User-Agent", "agents")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &statusError{url: rawURL, status: resp.Status, retryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchLimit))
	if err != nil {
		return nil, fmt.Errorf("get %s: read body: %w", rawURL, err)
	}
	return body, nil
}

// statusError is a non-2xx answer; retryAfter is the server's Retry-After, if any.
type statusError struct {
	url, status string
	retryAfter  time.Duration
}

func (e *statusError) Error() string { return "get " + e.url + ": " + e.status }

// maxRetryAfter caps how long a Retry-After header can make a sync wait.
const maxRetryAfter = 30 * time.Second

// retryAfter reads a Retry-After header in seconds (the HTTP-date form is
// ignored), capped at maxRetryAfter.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0
	}
	return min(time.Duration(n)*time.Second, maxRetryAfter)
}
