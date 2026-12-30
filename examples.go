package mz

import (
	"embed"
	"maps"
	"strings"
)

//go:embed docs/guide.md
var guide string

// Guide returns a compact introduction for an agent tool description.
func Guide() string { return guide }

//go:embed examples/*.mz
var exampleFiles embed.FS

var examples = loadExamples()

func loadExamples() map[string]string {
	entries, err := exampleFiles.ReadDir("examples")
	if err != nil {
		panic(err)
	}
	programs := make(map[string]string, len(entries))
	for _, entry := range entries {
		data, err := exampleFiles.ReadFile("examples/" + entry.Name())
		if err != nil {
			panic(err)
		}
		programs[strings.TrimSuffix(entry.Name(), ".mz")] = string(data)
	}
	return programs
}

// Examples returns a caller-owned map of runnable programs keyed by name.
// Hosts can include selected programs in a tool description.
func Examples() map[string]string { return maps.Clone(examples) }

func (ev *evaluator) examples(args []any) any {
	if len(args) == 0 {
		names := sortedKeys(ev, examples)
		result := make([]any, len(names))
		for i, name := range names {
			result[i] = ev.str(name)
		}
		return result
	}
	name := ev.text(args[0])
	src, ok := examples[name]
	if !ok {
		ev.fail("unknown example %q", name)
	}
	return ev.str(src)
}
