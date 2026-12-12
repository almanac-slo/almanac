package storage

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Keep production dependencies independent of HTTP generation. Projection
// contract tests intentionally compare the two representations.
func TestStoragePackageBoundaries(t *testing.T) {
	const root = "github.com/dsolsona/almanac/internal/"
	for _, pkg := range []string{"storage", "projection", "processing", "alert", "sli", "slo", "backfill", "maintenance"} {
		files, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("reading %s: %v", pkg, err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range file.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				name, internal := strings.CutPrefix(dep, root)
				top, _, _ := strings.Cut(name, "/")
				transport := internal && (top == "api" || strings.HasSuffix(top, "http"))
				database := internal && top == "storage" || strings.HasPrefix(dep, "github.com/jackc/pgx/")
				if transport || pkg != "storage" && database {
					t.Errorf("%s imports %s", path, dep)
				}
			}
		}
	}
}
