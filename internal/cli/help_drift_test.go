package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func TestRegisteredFlagsAreDocumentedInHelpAndKnownToNormalizer(t *testing.T) {
	cmd := &cobra.Command{Use: "go-mcp-proxy"}
	addFlags(cmd, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	documentedLong, documentedShort := documentedHelpFlags(helpText)
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		longName := "--" + flag.Name
		if !documentedLong[longName] {
			t.Errorf("registered flag %s is missing from help text", longName)
		}
		if !isKnownFlag(longName) {
			t.Errorf("registered flag %s is missing from isKnownFlag", longName)
		}
		if flag.Shorthand != "" {
			shortName := "-" + flag.Shorthand
			if !documentedShort[shortName] {
				t.Errorf("registered shorthand %s for %s is missing from help text", shortName, longName)
			}
			if !isKnownFlag(shortName) {
				t.Errorf("registered shorthand %s for %s is missing from isKnownFlag", shortName, longName)
			}
		}
	})

	for _, helpFlag := range []string{"--help", "-h"} {
		if !isKnownFlag(helpFlag) {
			t.Errorf("%s is missing from isKnownFlag", helpFlag)
		}
	}
}

func documentedHelpFlags(help string) (map[string]bool, map[string]bool) {
	beforeExamples, _, _ := strings.Cut(help, "\nExamples:")
	longFlags := map[string]bool{}
	shortFlags := map[string]bool{}
	for _, field := range strings.FieldsFunc(beforeExamples, helpFlagDelimiter) {
		token := strings.Trim(field, "[]{}(),.|")
		if strings.HasPrefix(token, "--") && len(token) > 2 {
			longFlags[token] = true
		}
		if strings.HasPrefix(token, "-") && !strings.HasPrefix(token, "--") && len(token) == 2 {
			shortFlags[token] = true
		}
	}
	return longFlags, shortFlags
}

func helpFlagDelimiter(r rune) bool {
	switch r {
	case ' ', '\n', '\t', ',', '[', ']', '(', ')', '|':
		return true
	default:
		return false
	}
}
