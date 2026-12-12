package add

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/compose-spec/compose-go/v2/dotenv"

	"rdt/internal/history"
)

// EnvironmentOptions selects an optional write operation for the project.
type EnvironmentOptions struct {
	WriteExample bool
	Generate     []string
}

// EnvironmentResult reports names and changes without including values.
type EnvironmentResult struct {
	Required []string `json:"required"`
	File     string   `json:"file,omitempty"`
	Added    []string `json:"added,omitempty"`
	Skipped  []string `json:"skipped,omitempty"`
}

// PrepareEnvironment lists required interpolation variables and optionally writes one environment file.
func PrepareEnvironment(files []string, options EnvironmentOptions) (EnvironmentResult, error) {
	generate := len(options.Generate) != 0
	if len(files) == 0 || slices.Contains(files, "") {
		return environmentFailure(InputFailure, "compose env requires one or more non-empty -f paths")
	}
	if options.WriteExample && generate {
		return environmentFailure(InputFailure, "use --write-example or --generate in a single invocation")
	}
	required, sources, err := requiredEnvironment(files)
	if err != nil {
		return EnvironmentResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	names := slices.AppendSeq(make([]string, 0, len(required)), maps.Keys(required))
	slices.Sort(names)
	result := EnvironmentResult{Required: names}
	if generate {
		selected := make(map[string]bool, len(options.Generate))
		for _, name := range options.Generate {
			if !required[name] {
				return environmentFailure(InputFailure, "--generate expects a required variable name from the selected Compose files")
			}
			selected[name] = true
		}
		names = slices.Sorted(maps.Keys(selected))
		result.File = ".env"
	} else if options.WriteExample {
		result.File = ".env.example"
	} else {
		return result, nil
	}

	root, err := os.OpenRoot(filepath.Dir(files[0]))
	if err != nil {
		return environmentFailure(ProjectFailure, "cannot open the Compose project directory")
	}
	defer root.Close()
	target, err := readCompose(root, result.File)
	if err != nil {
		return environmentFailure(ProjectFailure, fmt.Sprintf("cannot read %s as a regular project file", result.File))
	}
	for _, source := range sources {
		if target.info != nil && os.SameFile(source, target.info) {
			return environmentFailure(InputFailure, "the environment file is also a selected Compose input")
		}
	}
	// A synthetic lookup keeps parsing independent of real environment values.
	existing, err := dotenv.ParseWithLookup(bytes.NewReader(target.data), func(string) (string, bool) {
		return "placeholder", true
	})
	if err != nil {
		return environmentFailure(ProjectFailure, fmt.Sprintf("cannot parse %s; existing contents were preserved", result.File))
	}
	for _, name := range names {
		_, declared := existing[name]
		_, exported := os.LookupEnv(name)
		if declared || (generate && exported) {
			result.Skipped = append(result.Skipped, name)
		} else {
			result.Added = append(result.Added, name)
		}
	}
	if len(result.Added) == 0 {
		return result, nil
	}

	data := appendEnvironment(target.data, result.Added, generate)
	var record cleanupRecord
	if names, err := cleanupScope(files); err == nil {
		record = cleanupRecord{Compose: names, Env: &ownedEnvironment{
			ownedFile: ownedFile{Path: result.File, Hash: sha256.Sum256(data)},
			Size:      len(data), Names: result.Added,
		}}
	}
	written, err := apply(root, target, nil, data, nil, generate, historyEntry(history.Environment, target, 1, nil), writeOptions{}, record)
	if err != nil {
		if !written {
			return EnvironmentResult{}, &Failure{Kind: ApplyFailure, Err: err}
		}
		return result, &Failure{Kind: ApplyFailure, Err: err}
	}
	return result, nil
}

func appendEnvironment(existing []byte, names []string, generate bool) []byte {
	lineEnd := "\n"
	if bytes.Contains(existing, []byte("\r\n")) {
		lineEnd = "\r\n"
	}
	data := slices.Clone(existing)
	if len(data) != 0 && data[len(data)-1] != '\n' {
		data = append(data, lineEnd...)
	}
	for _, name := range names {
		data = append(data, name...)
		data = append(data, '=')
		if generate {
			data = append(data, rand.Text()...)
		}
		data = append(data, lineEnd...)
	}
	return data
}

func environmentFailure(kind FailureKind, message string) (EnvironmentResult, error) {
	return EnvironmentResult{}, &Failure{Kind: kind, Err: errors.New(message)}
}
