package web

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// searchTimeout bounds how long a single search may hold the index database. When it
// elapses (or the client disconnects) the running query is interrupted.
const searchTimeout = 15 * time.Second

type searchOptions struct {
	parsed        iteminfo.SearchOptions
	sources       []string
	searchScope   string
	combinedPath  map[string]string // source -> combinedPath
	largest       bool
	useWildcard   bool
	olderThanUnix int64 // optional; 0 = unset. Modified time must be strictly before this Unix second.
	newerThanUnix int64 // optional; 0 = unset. Modified time must be >= this Unix second.
}

// scopedSourcePath is one repeated "scope" query value using "sourceName:relativePath"
// (split on the first ':'). Path is relative within the user's scope for that source; an
// empty path after ':' means "/" . Example: scope=mydisk:/photos&scope=backup:/archive
type scopedSourcePath struct {
	source  string
	relPath string
}

// searchHandler handles search requests for files based on the provided query.
//
// Per-source search scope:
//
//	Repeated query parameter "scope" with the value "sourceName:relativePath",
//	split on the first colon. Encode the whole value with normal query string rules (e.g. %3A for ':').
//	Examples:
//	  ?scope=mydisk:/&scope=backup:/Photos
//	Duplicate source names: the last repeated scope for that source wins.
//
// When scope is omitted, each listed source is searched from the root of the user's scope.
//
// Query parameters:
// - query: Structured filter prefix, or full search string when "terms" parameters are not used
// - terms: Repeated query parameter; each value is one literal search term. OR-combined by default; use termJoin=and for AND.
// - termJoin: Optional; "and" requires every term to match; any other value keeps OR semantics (default).
// - sources: Comma-separated list of source names when not using repeated scope=source:path params
// - scope: Repeated "sourceName:relativePath" per source
// - olderThan: Optional Unix time in seconds; only items modified strictly before this instant
// - newerThan: Optional Unix time in seconds; only items modified on or after this instant
// - useWildcard: Optional; when true, file names are matched with SQLite GLOB (wildcards) instead of substring search
//
// @Summary Search Files
// @Description Searches for files matching the provided query. Returns file paths and metadata based on the user's session and scope. Supports searching across multiple sources when using the 'sources' parameter.
// @Tags Tools
// @Accept json
// @Produce json
// @Param query query string false "Filter prefix or full search text; no minimum length is enforced (clients enforce minSearchLength)"
// @Param terms query []string false "Repeated: one literal search term per parameter; combined with OR unless termJoin=and"
// @Param sources query string false "Comma-separated source names when not using repeated scope=source:path"
// @Param scope query []string false "Repeated: 'sourceName:relativePath' per source"
// @Param olderThan query int false "Unix seconds; only results modified strictly before this time"
// @Param newerThan query int false "Unix seconds; only results modified on or after this time"
// @Param includeFolders query bool false "Include directories in size analysis"
// @Param useWildcard query bool false "When true, match indexed file names with SQLite GLOB (wildcard patterns)"
// @Param limit query int false "Requested advanced search limit, capped by server.searchResultsLimit (default 1000) and a hard max of 5000; omitted for quick search (100)"
// @Param termJoin query string false "Optional: 'and' to require all repeated 'terms' match; default is OR"
// @Success 200 {array} indexing.SearchResult "List of search results with source field populated"
// @Failure 400 {object} map[string]string "Bad Request"
// @Router /api/tools/search [get]
func searchHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	searchOptions, err := prepSearchOptions(r, d)
	if err != nil {
		return http.StatusBadRequest, err
	}
	indexes := make(map[string]*indexing.Index, len(searchOptions.sources))
	scopeBySource := make(map[string]string, len(searchOptions.sources))
	for _, source := range searchOptions.sources {
		index := indexing.GetIndex(source)
		perms, err := effectiveFilePerms(d, source)
		if index == nil || err != nil || !perms.View {
			return http.StatusForbidden, fmt.Errorf("user is not allowed to view this source")
		}
		scope, err := d.User.GetScopeForSourceName(source)
		if err != nil || !toolPathVisible(index, scope, scope, d.User.Username, "", searchOptions.combinedPath[source], true) {
			return http.StatusForbidden, fmt.Errorf("user is not allowed to access this location")
		}
		scopeBySource[source] = scope
		indexes[source] = index
	}

	parsed := searchOptions.parsed
	parsed.IncludeFolders = searchOptions.largest && r.URL.Query().Get("includeFolders") == "true"
	parsed.Visible = func(source, path string, isDir bool) bool {
		index := indexes[source]
		return index != nil && toolPathVisible(index, searchOptions.combinedPath[source], scopeBySource[source], d.User.Username, d.User.HideFileExt, path, isDir)
	}

	searchSize := indexing.DefaultSearchResults
	if searchOptions.largest {
		searchSize = 200
	} else if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		requested, err := strconv.Atoi(rawLimit)
		if err != nil || requested < 1 {
			return http.StatusBadRequest, fmt.Errorf("limit must be a positive integer")
		}
		searchSize = min(requested, settings.Config.Server.SearchResultsLimit, indexing.MaxSearchResultsLimit)
	}

	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()

	var response []*indexing.SearchResult
	if len(searchOptions.sources) == 1 {
		source := searchOptions.sources[0]
		response = indexes[source].SearchParsed(ctx, parsed, searchOptions.combinedPath[source], searchOptions.largest, searchSize, searchOptions.olderThanUnix, searchOptions.newerThanUnix, searchOptions.useWildcard)
	} else {
		response = indexing.SearchMultiSourcesParsed(ctx, parsed, searchOptions.sources, searchOptions.combinedPath, searchOptions.largest, searchSize, searchOptions.olderThanUnix, searchOptions.newerThanUnix, searchOptions.useWildcard)
	}

	if searchOptions.largest {
		if err := sizeVisibleFolders(ctx, response, searchOptions.combinedPath, scopeBySource, d); err != nil {
			return http.StatusServiceUnavailable, fmt.Errorf("could not calculate visible folder sizes")
		}
	}
	filtered := make([]*indexing.SearchResult, 0, len(response))
	for _, result := range response {
		if searchOptions.largest && result.Type == "directory" && result.Size <= int64(parsed.LargerThan)*1024*1024 && parsed.LargerThan > 0 {
			continue
		}
		combinedPath := searchOptions.combinedPath[result.Source]
		// Remove the user scope from the path (modifying in place is safe - these are fresh allocations)
		result.Path = strings.TrimPrefix(result.Path, combinedPath)
		if result.Path == "" {
			result.Path = "/"
		}
		filtered = append(filtered, result)
	}
	return RenderJSON(w, r, filtered)
}

// Indexed directory sizes include descendants the requesting user may not be
// able to see. Roll up visible files once per source for returned directories.
func sizeVisibleFolders(ctx context.Context, results []*indexing.SearchResult, scanRoots, userScopes map[string]string, d *Context) error {
	folders := make(map[string]map[string]*indexing.SearchResult)
	for _, result := range results {
		if result.Type != "directory" {
			continue
		}
		if folders[result.Source] == nil {
			folders[result.Source] = make(map[string]*indexing.SearchResult)
		}
		result.Size = 0
		folders[result.Source][path.Clean(result.Path)] = result
	}
	for source, candidates := range folders {
		index := indexing.GetIndex(source)
		if index == nil {
			return fmt.Errorf("index not found")
		}
		rows, err := indexing.GetIndexDB().SearchItems(ctx, source, scanRoots[source], false, nil)
		if err != nil {
			return err
		}
		for rows.Next() {
			var name, filePath, fileType string
			var size, created, modified int64
			var isDir, hasPreview bool
			if err := rows.Scan(&filePath, &name, &size, &created, &modified, &fileType, &isDir, &hasPreview); err != nil {
				rows.Close()
				return err
			}
			if isDir || !toolPathVisible(index, scanRoots[source], userScopes[source], d.User.Username, d.User.HideFileExt, filePath, false) {
				continue
			}
			for parent := path.Dir(filePath); ; parent = path.Dir(parent) {
				if folder := candidates[parent]; folder != nil {
					folder.Size += size
				}
				if parent == "/" || parent == "." {
					break
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// parseRepeatedScopeParams interprets repeated "scope" query values as "sourceName:relativePath".
func parseRepeatedScopeParams(scopeQueryValues []string) ([]scopedSourcePath, error) {
	var clauses []scopedSourcePath
	for _, raw := range scopeQueryValues {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		idx := strings.IndexByte(raw, ':')
		if idx <= 0 {
			return nil, fmt.Errorf("invalid scope parameter %q: use scope=sourceName:relativePath", raw)
		}
		src := strings.TrimSpace(raw[:idx])
		if src == "" {
			return nil, fmt.Errorf("invalid scope parameter %q: empty source name before ':'", raw)
		}
		pathPart := strings.TrimSpace(raw[idx+1:])
		if pathPart == "" {
			pathPart = "/"
		}
		cleanPath, err := utils.SanitizePath(pathPart)
		if err != nil {
			return nil, fmt.Errorf("invalid path in scope parameter %q: %v", raw, err)
		}
		clauses = append(clauses, scopedSourcePath{source: src, relPath: cleanPath})
	}
	return clauses, nil
}

func prepSearchOptions(r *http.Request, d *Context) (*searchOptions, error) {
	query := r.URL.Query().Get("query")
	rawTerms := r.URL.Query()["terms"]
	termJoin := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("termJoin")))
	matchAllTerms := termJoin == "and"
	sourcesParam := r.URL.Query().Get("sources")
	scopeValues := r.URL.Query()["scope"]
	largest := r.URL.Query().Get("largest") == "true"
	wildRaw := strings.TrimSpace(r.URL.Query().Get("useWildcard"))
	useWildcard := strings.EqualFold(wildRaw, "true") || wildRaw == "1"
	olderThanUnix, err := parseOptionalUnixQueryParam("olderThan", r.URL.Query().Get("olderThan"))
	if err != nil {
		return nil, err
	}
	newerThanUnix, err := parseOptionalUnixQueryParam("newerThan", r.URL.Query().Get("newerThan"))
	if err != nil {
		return nil, err
	}

	scopedClauses, err := parseRepeatedScopeParams(scopeValues)
	if err != nil {
		return nil, err
	}

	normalizedTerms := make([]string, 0, len(rawTerms))
	for _, t := range rawTerms {
		t = strings.TrimSpace(t)
		if t != "" {
			normalizedTerms = append(normalizedTerms, t)
		}
	}

	parsed := iteminfo.BuildSearchOptionsFromQuery(query, normalizedTerms, matchAllTerms)

	var sources []string
	combinedPathMap := make(map[string]string)
	var searchScopeOut string

	if len(scopedClauses) > 0 {
		pathBySource := make(map[string]string)
		for _, c := range scopedClauses {
			if _, ok := pathBySource[c.source]; !ok {
				sources = append(sources, c.source)
			}
			pathBySource[c.source] = c.relPath
		}
		for _, source := range sources {
			index := indexing.GetIndex(source)
			if index == nil {
				return nil, fmt.Errorf("index not found for source %s", source)
			}
			userscope, err := d.User.GetScopeForSourceName(source)
			if err != nil {
				return nil, err
			}
			rel := strings.TrimPrefix(pathBySource[source], ".")
			combinedPathMap[source] = index.MakeIndexPath(filepath.Join(userscope, rel), true).String()
		}
	} else {
		if sourcesParam == "" {
			return nil, fmt.Errorf("'sources' or repeated scope=sourceName:path query parameters are required")
		}
		sources = strings.Split(sourcesParam, ",")
		for i := range sources {
			sources[i] = strings.TrimSpace(sources[i])
		}

		for _, source := range sources {
			index := indexing.GetIndex(source)
			if index == nil {
				return nil, fmt.Errorf("index not found for source %s", source)
			}
		}

		searchScopeOut = "/"

		if len(sources) > 1 {
			searchScopeOut = ""
		}

		for _, source := range sources {
			index := indexing.GetIndex(source)
			userscope, err := d.User.GetScopeForSourceName(source)
			if err != nil {
				return nil, err
			}
			combinedPathMap[source] = index.MakeIndexPath(filepath.Join(userscope, searchScopeOut), true).String()
		}
	}

	return &searchOptions{
		parsed:        parsed,
		sources:       sources,
		searchScope:   searchScopeOut,
		combinedPath:  combinedPathMap,
		largest:       largest,
		useWildcard:   useWildcard,
		olderThanUnix: olderThanUnix,
		newerThanUnix: newerThanUnix,
	}, nil
}

func parseOptionalUnixQueryParam(name, raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: must be a non-negative Unix timestamp in seconds", name)
	}
	if v > math.MaxInt64 {
		return 0, fmt.Errorf("invalid %s: value too large", name)
	}
	return int64(v), nil
}
