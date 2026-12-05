package environ

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	dagger "dagger.io/dagger/core"
	"gorm.io/gorm/clause"
)

type FileStat struct {
	Uri   string `json:"uri"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Size  int    `json:"size"`
	Hash  string `json:"hash,omitempty"`
	Ctime int64  `json:"ctime,omitempty"`
	Mtime int64  `json:"mtime,omitempty"`
}

type DirList struct {
	Uri     string     `json:"uri"`
	Path    string     `json:"path"`
	Entries []DirEntry `json:"entries"`
}

type DirEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

type DiffInfo struct {
	PrevUri string `json:"prev"`
	NextUri string `json:"next"`

	AddPaths []string `json:"addPaths"`
	ModPaths []string `json:"modPaths"`
	DelPaths []string `json:"delPaths"`

	Patch string            `json:"patch"`
	Files map[string]string `json:"files"`

	Errors []string `json:"errors"`
}

// we'll need a way to specify other Uri, and if not set, use this "genesis/0" assumption
func (le *localEnviron) getDagDir(envUri string, diff bool) (*dagger.Directory, error) {
	_, env, err := le.LookupEnviron(envUri)
	if err != nil {
		return nil, fmt.Errorf("while looking up environ(%s): %w", envUri, err)
	}
	d := env.Directory(".")
	if diff {
		origUri := ReplaceTag(envUri, "0")
		if envUri == origUri {
			return d, nil
		}
		_, orig, err := le.LookupEnviron(origUri)
		if err != nil {
			return nil, fmt.Errorf("while looking up orig environ(%s): %w", envUri, err)
		}
		od := orig.Directory(".")
		d = od.Diff(d)
	}

	return d, nil
}

func (le *localEnviron) Stat(envUri, path string, diff bool) (*FileStat, error) {
	// fmt.Println("le.Stat", envUri, path)
	d, err := le.getDagDir(envUri, diff)
	if err != nil {
		return nil, fmt.Errorf("while getting base fs(%s): %s %v %w", envUri, path, diff, err)
	}

	// more fucking reshaping... seriously, fuck vscode for having shitty Uri implementation
	parseUri := envUri
	if !strings.Contains(parseUri, "://") {
		parseUri = "oci://" + parseUri
	}
	ruri, err := url.Parse(parseUri)
	if err != nil {
		return nil, fmt.Errorf("while parsing uri(%s): %w", envUri, err)
	}

	if path == "" {
		path = ruri.Query().Get("path")
	}

	ok, err := d.Exists(le.ctx, path, dagger.DirectoryExistsOpts{})
	if err != nil || !ok {
		return nil, fmt.Errorf("while looking up path(%s): %v %w", path, ok, err)
	}
	if !ok {
		return nil, fmt.Errorf("file not found(%s): %v %w", path, ok, err)
	}

	stat := &FileStat{
		Uri:  envUri,
		Path: path,
		// Ctime: row.CreatedAt.UnixMicro(), // this should be the first time the file showed up
		// Mtime: row.UpdatedAt.UnixMicro(), // this should be the current env time (create/update likely always the same, unless we add names or allow changing uri?)
	}
	// fmt.Println("le.Stat.found", row, stat)

	// is it a directory?
	ok, _ = d.Exists(le.ctx, path, dagger.DirectoryExistsOpts{ExpectedType: dagger.ExistsTypeDirectoryType})
	if ok {
		stat.Dir = true
	} else {
		stat.Size, err = d.File(path).Size(le.ctx)
		if err != nil {
			// fmt.Println("error:", err)
			return nil, fmt.Errorf("while getting size for file(%s): %w", path, err)
		}
	}

	return stat, nil
}

const MaxReadLines = 2000

type FileRange struct {
	Content   string
	StartLine int
	EndLine   int
	Truncated bool
}

// ReadFileRange reads one-based, inclusive lines from a file. At most
// MaxReadLines are returned, and Truncated reports whether more lines remain.
func (le *localEnviron) ReadFileRange(envUri, path string, startLine, endLine int) (FileRange, error) {
	if startLine == 0 {
		startLine = 1
	}
	if startLine < 1 {
		return FileRange{}, fmt.Errorf("startLine must be at least 1")
	}
	if endLine != 0 && endLine < startLine {
		return FileRange{}, fmt.Errorf("endLine must be greater than or equal to startLine")
	}

	limit := MaxReadLines
	if endLine != 0 && endLine-startLine+1 < limit {
		limit = endLine - startLine + 1
	}
	d, err := le.getDagDir(envUri, false)
	if err != nil {
		return FileRange{}, fmt.Errorf("while getting base fs(%s): %s %w", envUri, path, err)
	}
	content, err := d.File(path).Contents(le.ctx, dagger.FileContentsOpts{
		OffsetLines: startLine - 1,
		LimitLines:  limit + 1,
	})
	if err != nil {
		return FileRange{}, fmt.Errorf("while getting contents(%s): %w", path, err)
	}

	trailingNewline := strings.HasSuffix(content, "\n")
	lines := []string{}
	if content != "" {
		lines = strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	}
	truncated := len(lines) > limit
	if truncated {
		lines = lines[:limit]
	}
	content = strings.Join(lines, "\n")
	if trailingNewline && len(lines) > 0 {
		content += "\n"
	}
	result := FileRange{
		Content:   content,
		StartLine: startLine,
		Truncated: truncated,
	}
	if len(lines) > 0 {
		result.EndLine = startLine + len(lines) - 1
	}
	return result, nil
}

func (le *localEnviron) ReadFile(envUri, path string, diff bool) (string, error) {
	// fmt.Println("le.Stat", envUri, path)
	d, err := le.getDagDir(envUri, diff)
	if err != nil {
		return "", fmt.Errorf("while getting base fs(%s): %s %v %w", envUri, path, diff, err)
	}

	// more fukcing reshaping... seriously, fuck vscode for having shitty Uri implementation
	parseUri := envUri
	if !strings.Contains(parseUri, "://") {
		parseUri = "oci://" + parseUri
	}
	ruri, err := url.Parse(parseUri)
	if err != nil {
		return "", fmt.Errorf("while parsing uri(%s): %w", envUri, err)
	}
	if path == "" {
		path = ruri.Query().Get("path")
	}

	content, err := d.File(path).Contents(le.ctx, dagger.FileContentsOpts{
		OffsetLines: 0,
		LimitLines:  2000,
	})
	if err != nil {
		return "", fmt.Errorf("while getting contents(%s): %w", path, err)
	}

	return content, nil
}

func (le *localEnviron) ReadDirectory(envUri, path string, diff bool) (*DirList, error) {
	// fmt.Println("le.ReadDirectory.input", envUri, path, diff)
	d, err := le.getDagDir(envUri, diff)
	if err != nil {
		return nil, fmt.Errorf("while getting base fs(%s): %s %v %w", envUri, path, diff, err)
	}
	// fmt.Println("le.ReadDirectory.lookup", table)

	// more fucking reshaping... seriously, fuck vscode for having shitty Uri implementation
	// we need to move this to vscode, it should not be handled in the environ service
	parseUri := envUri
	if !strings.Contains(parseUri, "://") {
		parseUri = "oci://" + parseUri
	}
	ruri, err := url.Parse(parseUri)
	if err != nil {
		return nil, fmt.Errorf("while parsing uri(%s): %w", envUri, err)
	}
	if path == "" {
		path = ruri.Query().Get("path")
	}
	// fmt.Println("le.ReadDirectory.vars", ruri, path, diff)

	envEntries, err := d.Directory(path).Entries(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while listing directory(%s): %w", path, err)
	}
	// fmt.Println("le.ReadDirectory.envEntries", envEntries)

	entries := []DirEntry{}
	for _, e := range envEntries {
		realPath := filepath.Join(path, e)
		// they must exist since we already go them
		ok, _ := d.Exists(le.ctx, realPath, dagger.DirectoryExistsOpts{ExpectedType: dagger.ExistsTypeDirectoryType})

		// Fallback: Exists(Directory) can return false for implicit directories in Diff layers
		// So we double check by trying to list it
		if !ok {
			_, err := d.Directory(realPath).Entries(le.ctx)
			if err == nil {
				ok = true
			}
		}

		// fmt.Printf("le.ReadDirectory.entry: path=%q real=%q isDir=%v\n", path, realPath, ok)
		entries = append(entries, DirEntry{Name: e, Dir: ok})
	}

	return &DirList{
		Uri:     envUri,
		Path:    path,
		Entries: entries,
	}, nil
}

func (le *localEnviron) GrepDirectory(envUri, path, glob, pattern string, diff bool) ([]dagger.SearchResult, error) {
	d, err := le.getDagDir(envUri, diff)
	if err != nil {
		return nil, fmt.Errorf("while getting base fs(%s): %s %v %w", envUri, pattern, diff, err)
	}

	opts := dagger.DirectorySearchOpts{
		Limit:       42,
		SkipIgnored: true,
	}
	if path != "" {
		opts.Paths = []string{path}
	}
	if glob != "" {
		opts.Globs = []string{glob}
	}
	results, err := d.Search(le.ctx, pattern, opts)
	if err != nil {
		return nil, fmt.Errorf("while searching environment(%s): %w", envUri, err)
	}

	return results, nil
}

func (le *localEnviron) GlobDirectory(envUri, pattern string, diff bool) ([]string, error) {
	d, err := le.getDagDir(envUri, diff)
	if err != nil {
		return nil, fmt.Errorf("while getting base fs(%s): %s %v %w", envUri, pattern, diff, err)
	}

	results, err := d.Glob(le.ctx, pattern)
	if err != nil {
		return nil, fmt.Errorf("while globbing environment(%s): %w", envUri, err)
	}
	if len(results) > 42 {
		results = append(results[:42], "... results truncated")
	}

	return results, nil
}

func (le *localEnviron) FindAgentFiles(envUri string) (map[string]string, error) {
	_, env, err := le.LookupEnviron(envUri)
	if err != nil {
		return nil, fmt.Errorf("while looking up environment(%s): %w", envUri, err)
	}

	results := make(map[string]string)
	agents, err := env.Directory(".").Glob(le.ctx, "**/AGENTS.md")
	if err != nil {
		return nil, fmt.Errorf("while globbing for agents (%s): %w", envUri, err)
	}
	for _, path := range agents {
		contents, err := env.Directory(".").File(path).Contents(le.ctx)
		if err != nil {
			return nil, fmt.Errorf("while reading agents.md (%s): %w", envUri, err)
		}
		results[path] = contents
	}

	claude, err := env.Directory(".").Glob(le.ctx, "**/CLAUDE.md")
	if err != nil {
		return nil, fmt.Errorf("while globbing for claude (%s): %w", envUri, err)
	}
	for _, path := range claude {
		contents, err := env.Directory(".").File(path).Contents(le.ctx)
		if err != nil {
			return nil, fmt.Errorf("while reading claude.md (%s): %w", envUri, err)
		}
		results[path] = contents
	}

	gemini, err := env.Directory(".").Glob(le.ctx, "**/GEMINI.md")
	if err != nil {
		return nil, fmt.Errorf("while globbing for gemini (%s): %w", envUri, err)
	}
	for _, path := range gemini {
		contents, err := env.Directory(".").File(path).Contents(le.ctx)
		if err != nil {
			return nil, fmt.Errorf("while reading gemini.md (%s): %w", envUri, err)
		}
		results[path] = contents
	}

	return results, nil
}

func (le *localEnviron) Watch(envUri, path string, excludes []string, recursive bool) (any, error) {

	return nil, nil
}

func (le *localEnviron) DiffDirectory(prevUri, nextUri string) (*DiffInfo, error) {
	// fmt.Printf("le.DiffDirectory: prev=%s next=%s\n", prevUri, nextUri)
	if prevUri == "" {
		prevUri = ReplaceTag(nextUri, "0")
	}

	_, prev, err := le.LookupEnviron(prevUri)
	if err != nil {
		// fmt.Println("dirdiff.lookup.prev.error:", err)
		return nil, fmt.Errorf("while looking up environment(%s): %w", prevUri, err)
	}

	prevDir := prev.Directory(".")
	_, next, err := le.LookupEnviron(nextUri)
	if err != nil {
		// fmt.Println("dirdiff.lookup.next.error:", err)
		return nil, fmt.Errorf("while looking up environment(%s): %w", nextUri, err)
	}
	nextDir := next.Directory(".")

	// fmt.Println("le.DiffDirectory: calculating changes", prevUri, nextUri)
	changes := nextDir.Changes(prevDir)

	addpaths, err := changes.AddedPaths(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting AddPaths(%s): %w", nextUri, err)
	}

	modpaths, err := changes.ModifiedPaths(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting ModPaths(%s): %w", nextUri, err)
	}

	delpaths, err := changes.RemovedPaths(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting DelPaths(%s): %w", nextUri, err)
	}

	// fmt.Printf("le.DiffDirectory: paths count: add=%d mod=%d del=%d\n", len(addpaths), len(modpaths), len(delpaths))

	// gather current files
	diffFiles := make(map[string]string)
	diffErrs := make([]string, 0)
	for _, fp := range addpaths {
		// it appears this is how they are distinguished in the string, which is better than nothing!
		if strings.HasSuffix(fp, "/") {
			continue
		}

		f, err := next.File(fp).Contents(le.ctx)
		if err != nil {
			err = fmt.Errorf("while reading %q: %w", fp, err)
			diffErrs = append(diffErrs, err.Error())
		}

		diffFiles[fp] = f
	}
	for _, fp := range modpaths {
		// it appears this is how they are distinguished in the string, which is better than nothing!
		if strings.HasSuffix(fp, "/") {
			continue
		}

		f, err := next.File(fp).Contents(le.ctx)
		if err != nil {
			err = fmt.Errorf("while reading %q: %w", fp, err)
			diffErrs = append(diffErrs, err.Error())
		}

		diffFiles[fp] = f
	}

	// fmt.Println("le.DiffDirectory: generating patch")
	pfile := changes.AsPatch()
	patch, err := pfile.Contents(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting patch contents(%s): %w", nextUri, err)
	}

	// DO THIS LAST, so we don't break other reads above

	// ensure absolute (should we be doing this?) forgot why we needed it in the first place... probably some other thing making it into the path in vscode or something
	// somewhere we lose the `/` on the beginning of an absolute path and that broke something
	// ~~Now turing this off because (1) source control explorer is borked (2) we see diffs outside of the workdir~~
	// workdir, err := next.Workdir(le.ctx)
	// if err != nil {
	// 	return nil, fmt.Errorf("while looking up workdir(%s): %w", nextUri, err)
	// }

	// Far too many different intertwining path knots, we need to untangle it and make a good pattern (<img>?path=...&sid=...) because we also need sid everywhere it's tied to an env
	// Apparently not having / in the front means we see the image:Npath/to/file (unable to separate)
	for i, fp := range addpaths {
		if !strings.HasPrefix(fp, "/") {
			fp = "/" + fp
			addpaths[i] = fp
		}
		// addpaths[i] = filepath.Join(workdir, fp)
	}

	for i, fp := range modpaths {
		if !strings.HasPrefix(fp, "/") {
			fp = "/" + fp
			modpaths[i] = fp
		}
		// modpaths[i] = filepath.Join(workdir, fp)
	}

	for i, fp := range delpaths {
		if !strings.HasPrefix(fp, "/") {
			fp = "/" + fp
			delpaths[i] = fp
		}
		// delpaths[i] = filepath.Join(workdir, fp)
	}
	if !strings.Contains(prevUri, "://") {
		prevUri = "oci://" + prevUri
	}
	if !strings.Contains(nextUri, "://") {
		nextUri = "oci://" + nextUri
	}

	di := &DiffInfo{
		PrevUri:  prevUri,
		NextUri:  nextUri,
		AddPaths: addpaths,
		ModPaths: modpaths,
		DelPaths: delpaths,
		Patch:    patch,
		Files:    diffFiles,
		Errors:   diffErrs,
	}

	return di, nil
}

// DiffStats is a lightweight summary of the changes between two environ
// versions: file counts by change kind, line counts from the unified patch,
// and the git branch read from the next version's .git/HEAD. Unlike
// DiffDirectory it never reads changed file contents, so it is cheap enough
// for periodic status refreshes.
type DiffStats struct {
	PrevUri string `json:"prev"`
	NextUri string `json:"next"`

	Branch string `json:"branch"`

	AddFiles int `json:"addFiles"`
	ModFiles int `json:"modFiles"`
	DelFiles int `json:"delFiles"`

	AddLines int `json:"addLines"`
	DelLines int `json:"delLines"`
}

func (le *localEnviron) DiffStats(prevUri, nextUri string) (*DiffStats, error) {
	if prevUri == "" {
		prevUri = ReplaceTag(nextUri, "0")
	}
	prevUri = statsKeyUri(prevUri)
	nextUri = statsKeyUri(nextUri)

	// Environ versions are immutable: a recorded pair is always valid.
	if ds, ok := le.lookupStats(prevUri, nextUri); ok {
		return ds, nil
	}

	_, next, err := le.LookupEnviron(nextUri)
	if err != nil {
		return nil, fmt.Errorf("while looking up environment(%s): %w", nextUri, err)
	}
	nextDir := next.Directory(".")

	stats := &DiffStats{
		PrevUri: prevUri,
		NextUri: nextUri,
		Branch:  readGitBranch(nextDir, le.ctx),
	}

	if prevUri == nextUri {
		le.saveStats(stats)
		return stats, nil
	}

	_, prev, err := le.LookupEnviron(prevUri)
	if err != nil {
		return nil, fmt.Errorf("while looking up environment(%s): %w", prevUri, err)
	}

	changes := nextDir.Changes(prev.Directory("."))

	addpaths, err := changes.AddedPaths(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting AddPaths(%s): %w", nextUri, err)
	}
	modpaths, err := changes.ModifiedPaths(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting ModPaths(%s): %w", nextUri, err)
	}
	delpaths, err := changes.RemovedPaths(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting DelPaths(%s): %w", nextUri, err)
	}

	stats.AddFiles = countFilePaths(addpaths)
	stats.ModFiles = countFilePaths(modpaths)
	stats.DelFiles = countFilePaths(delpaths)

	patch, err := changes.AsPatch().Contents(le.ctx)
	if err != nil {
		return nil, fmt.Errorf("while getting patch contents(%s): %w", nextUri, err)
	}
	stats.AddLines, stats.DelLines = countPatchLines(patch)

	le.saveStats(stats)
	return stats, nil
}

// statsKeyUri normalizes an environ URI for stats keying: the diff depends
// only on registry/eid:tag, so scheme and query params are dropped.
func statsKeyUri(uri string) string {
	uri = strings.TrimPrefix(uri, "oci://")
	if i := strings.Index(uri, "?"); i >= 0 {
		uri = uri[:i]
	}
	return uri
}

func (le *localEnviron) lookupStats(prevUri, nextUri string) (*DiffStats, bool) {
	var row EnvironStats
	err := le.db.WithContext(le.ctx).
		Where(&EnvironStats{PrevUri: prevUri, NextUri: nextUri}).
		First(&row).Error
	if err != nil {
		return nil, false
	}
	return &DiffStats{
		PrevUri:  row.PrevUri,
		NextUri:  row.NextUri,
		Branch:   row.Branch,
		AddFiles: row.AddFiles,
		ModFiles: row.ModFiles,
		DelFiles: row.DelFiles,
		AddLines: row.AddLines,
		DelLines: row.DelLines,
	}, true
}

// LookupStatsBatch returns recorded stats for the given version pairs with a
// single query, for backfilling a session's history. Pairs are normalized
// like DiffStats; results are keyed by the input pair. Pairs without a
// record are absent from the result.
func (le *localEnviron) LookupStatsBatch(pairs [][2]string) map[[2]string]*DiffStats {
	out := make(map[[2]string]*DiffStats)
	raw := make(map[[2]string][2]string) // normalized pair -> input pair
	q := le.db.WithContext(le.ctx)
	for _, p := range pairs {
		prev, next := p[0], p[1]
		if next == "" {
			continue
		}
		if prev == "" {
			prev = ReplaceTag(next, "0")
		}
		n := [2]string{statsKeyUri(prev), statsKeyUri(next)}
		if _, ok := raw[n]; ok {
			continue
		}
		raw[n] = p
		q = q.Or("prev_uri = ? AND next_uri = ?", n[0], n[1])
	}
	if len(raw) == 0 {
		return out
	}
	var rows []EnvironStats
	if err := q.Find(&rows).Error; err != nil {
		return out
	}
	for _, row := range rows {
		key, ok := raw[[2]string{row.PrevUri, row.NextUri}]
		if !ok {
			continue
		}
		out[key] = &DiffStats{
			PrevUri:  row.PrevUri,
			NextUri:  row.NextUri,
			Branch:   row.Branch,
			AddFiles: row.AddFiles,
			ModFiles: row.ModFiles,
			DelFiles: row.DelFiles,
			AddLines: row.AddLines,
			DelLines: row.DelLines,
		}
	}
	return out
}

// saveStats best-effort persists a computed pair; concurrent duplicates are
// ignored since the result is immutable.
func (le *localEnviron) saveStats(ds *DiffStats) {
	row := EnvironStats{
		PrevUri:  ds.PrevUri,
		NextUri:  ds.NextUri,
		Branch:   ds.Branch,
		AddFiles: ds.AddFiles,
		ModFiles: ds.ModFiles,
		DelFiles: ds.DelFiles,
		AddLines: ds.AddLines,
		DelLines: ds.DelLines,
	}
	le.db.WithContext(le.ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&row)
}

// countFilePaths counts file entries, skipping directories (trailing "/").
func countFilePaths(paths []string) int {
	n := 0
	for _, p := range paths {
		if !strings.HasSuffix(p, "/") {
			n++
		}
	}
	return n
}

// countPatchLines counts added and removed lines in a unified patch,
// skipping the +++/--- file headers.
func countPatchLines(patch string) (added, removed int) {
	for _, line := range strings.Split(patch, "\n") {
		if strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

// readGitBranch best-effort reads the branch from .git/HEAD relative to the
// directory (the environ workdir). Returns "" when unavailable; a detached
// HEAD yields the short commit hash.
func readGitBranch(d *dagger.Directory, ctx context.Context) string {
	head, err := d.File(".git/HEAD").Contents(ctx)
	if err != nil {
		return ""
	}
	head = strings.TrimSpace(head)
	if ref, ok := strings.CutPrefix(head, "ref: "); ok {
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			return branch
		}
		return ref
	}
	if len(head) >= 7 {
		return head[:7]
	}
	return head
}
