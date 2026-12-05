package cmd

import (
	"bufio"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/clierr"
)

// Glossaries: lists of terms a translation keeps as written (brand and
// product names). `zebracat video translate` uses them.

var (
	glName      string
	glTerms     []string
	glTermsFile string
)

var glossaryCmd = &cobra.Command{
	Use:   "glossary",
	Short: "Your glossaries: terms a translation keeps as written",
}

var glossaryListCmd = &cobra.Command{
	Use:     "list",
	Short:   "List your glossaries",
	Example: `  zebracat glossary list`,
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return getAndEmit(pub + "/glossaries") },
}

var glossaryGetCmd = &cobra.Command{
	Use:     "get <glossary_id>",
	Short:   "Show one glossary and its terms",
	Example: `  zebracat glossary get 7`,
	Args:    cobra.ExactArgs(1),
	RunE:    func(cmd *cobra.Command, args []string) error { return getAndEmit(pub + "/glossaries/" + esc(args[0])) },
}

var glossaryCreateCmd = &cobra.Command{
	Use:   "create --name <name> --term <term>…",
	Short: "Create a glossary",
	Example: `  zebracat glossary create --name "Brand" --term Zebracat --term "Bean Co"
  zebracat glossary create --name "Products" --terms-file terms.txt`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		terms, err := glossaryTerms()
		if err != nil {
			return err
		}
		if strings.TrimSpace(glName) == "" || len(terms) == 0 {
			return clierr.Usage("a glossary needs --name and at least one --term (or --terms-file)")
		}
		return postAndEmit(pub+"/glossaries", map[string]any{"name": glName, "terms": terms})
	},
}

var glossaryUpdateCmd = &cobra.Command{
	Use:   "update <glossary_id>",
	Short: "Rename a glossary or replace its terms",
	Example: `  zebracat glossary update 7 --name "Brand names"
  zebracat glossary update 7 --terms-file terms.txt`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		body := map[string]any{}
		if cmd.Flags().Changed("name") {
			body["name"] = glName
		}
		terms, err := glossaryTerms()
		if err != nil {
			return err
		}
		if len(terms) > 0 {
			body["terms"] = terms
		}
		if len(body) == 0 {
			return clierr.Usage("nothing to change: pass --name, --term or --terms-file")
		}
		out, err := sendJSON("PUT", pub+"/glossaries/"+esc(args[0]), body)
		if err != nil {
			return err
		}
		return emit(out, nil)
	},
}

var glossaryDeleteCmd = &cobra.Command{
	Use:     "delete <glossary_id>",
	Short:   "Delete a glossary",
	Example: `  zebracat glossary delete 7`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return deleteAndEmit(pub+"/glossaries/"+esc(args[0]), args[0])
	},
}

// glossaryTerms is --term plus --terms-file (one term a line; blank lines skipped).
func glossaryTerms() ([]string, error) {
	terms := []string{}
	for _, t := range glTerms {
		if t = strings.TrimSpace(t); t != "" {
			terms = append(terms, t)
		}
	}
	if glTermsFile == "" {
		return terms, nil
	}
	var sc *bufio.Scanner
	if glTermsFile == "-" {
		sc = bufio.NewScanner(stdin)
	} else {
		f, err := os.Open(expandHome(glTermsFile))
		if err != nil {
			return nil, clierr.Usage("cannot read --terms-file %q: %v", glTermsFile, err)
		}
		defer f.Close()
		sc = bufio.NewScanner(f)
	}
	for sc.Scan() {
		if t := strings.TrimSpace(sc.Text()); t != "" {
			terms = append(terms, t)
		}
	}
	return terms, sc.Err()
}

func init() {
	for _, c := range []*cobra.Command{glossaryCreateCmd, glossaryUpdateCmd} {
		f := c.Flags()
		f.StringVar(&glName, "name", "", "The glossary's name (at most 100 characters)")
		f.StringArrayVar(&glTerms, "term", nil, "A term to keep as written (repeatable; at most 50 characters each)")
		f.StringVar(&glTermsFile, "terms-file", "", "Read terms from a file, one a line (- for stdin)")
	}
	glossaryCmd.AddCommand(glossaryListCmd, glossaryGetCmd, glossaryCreateCmd, glossaryUpdateCmd, glossaryDeleteCmd)
	rootCmd.AddCommand(glossaryCmd)
}
