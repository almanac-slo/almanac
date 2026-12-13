package internal_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Check production imports only. Contract tests compare domain and API types.
func TestPackageBoundaries(t *testing.T) {
	for _, pkg := range []string{
		"storage", "projection", "processing", "alert", "sli", "slo", "backfill", "maintenance",
		"agentprotocol", "httpwire", "agentcmd", "agentws", "datasourceclient", "agentclient", "setupclient",
	} {
		files, err := filepath.Glob(filepath.Join(pkg, "*.go"))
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
				if forbiddenImport(pkg, dep) {
					t.Errorf("%s imports %s", path, dep)
				}
			}
		}
	}
}

func forbiddenImport(pkg, dep string) bool {
	if dep == "database/sql" || strings.HasPrefix(dep, "github.com/jackc/pgx/") {
		return pkg != "storage"
	}
	name, internal := strings.CutPrefix(dep, "github.com/almanac-slo/almanac/internal/")
	if !internal {
		return false
	}
	top, _, _ := strings.Cut(name, "/")
	switch top {
	case "storage":
		return pkg != "storage"
	case "command", "agentcmd", "agentws":
		return true
	}
	switch pkg {
	case "agentprotocol":
		return true
	case "httpwire":
		return top != "telemetry"
	case "setupclient":
		return top == "datasourceclient"
	case "agentcmd", "agentws", "datasourceclient", "agentclient":
		return false
	default:
		return top == "api" || top == "httpwire" || strings.HasSuffix(top, "http")
	}
}
