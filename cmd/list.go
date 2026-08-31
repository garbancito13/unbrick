package cmd

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/garbancito13/unbrick/internal/snapshot"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all snapshots",
	RunE:  runList,
}

func init() {
	rootCmd.AddCommand(listCmd)
}

func runList(cmd *cobra.Command, args []string) error {
	summaries, err := snapshot.List()
	if err != nil {
		return err
	}
	if len(summaries) == 0 {
		fmt.Println("No snapshots yet — run 'unbrick save' to create one.")
		return nil
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tTIMESTAMP\tLABEL\tPACKAGES\tSERVICES\tCONFIGS")
	for _, s := range summaries {
		label := s.Label
		if label == "" {
			label = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\n",
			s.ID, s.Timestamp.Local().Format("2006-01-02 15:04:05"), label,
			s.Packages, s.Services, s.Configs)
	}
	return tw.Flush()
}
