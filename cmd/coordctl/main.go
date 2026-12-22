package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"example.com/agent_delivery_kit/internal/control"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: coordctl <claim|complete|context|decide|delivery-update|skip|status|summary|task-add> [flags]")
		return 2
	}

	switch args[0] {
	case "delivery-update":
		flags := flag.NewFlagSet("delivery-update", flag.ContinueOnError)
		flags.SetOutput(stderr)
		delivery := flags.String("delivery", "", "path to delivery JSON")
		patchPath := flags.String("patch", "", "path to JSON merge patch")
		correction := flags.String("correction", "", "existing correction ID to record")
		commit := flags.String("commit", "", "full local correction commit SHA")
		pushEvidence := flags.String("push-evidence", "", "verified push result JSON, relative to delivery")
		expected := flags.String("expected-sha256", "", "SHA-256 of the read snapshot, or absent for creation")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *delivery == "" || *expected == "" || flags.NArg() != 0 ||
			(*patchPath == "" && (*correction == "" || *commit == "")) ||
			(*patchPath != "" && (*correction != "" || *commit != "" || *pushEvidence != "")) {
			fmt.Fprintln(stderr, "usage: coordctl delivery-update --delivery <path> --expected-sha256 <digest|absent> (--patch <path> | --correction <id> --commit <sha> [--push-evidence <path>])")
			return 2
		}
		if *correction != "" {
			if err := control.UpdateDeliveryCorrection(*delivery, *correction, *commit, *pushEvidence, *expected); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			fmt.Fprintf(stdout, "updated delivery %s\n", *delivery)
			return 0
		}
		patch, err := os.ReadFile(*patchPath)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if err := control.UpdateDelivery(*delivery, patch, *expected); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "updated delivery %s\n", *delivery)
		return 0

	case "task-add":
		flags := flag.NewFlagSet("task-add", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		taskFile := flags.String("task-file", "", "path to one pending task JSON object")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *project == "" || *delivery == "" || *taskFile == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "project, delivery, and task-file are required")
			return 2
		}
		data, err := os.ReadFile(*taskFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		id, err := control.NewStore(*project).AddTask(*delivery, data)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "added pending task %s\n", id)
		return 0

	case "claim":
		flags := flag.NewFlagSet("claim", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		task := flags.String("task", "", "task ID")
		owner := flags.String("owner", "", "agent owner")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *project == "" || *delivery == "" || *task == "" || *owner == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "project, delivery, task, and owner are required")
			return 2
		}
		if err := control.NewStore(*project).Claim(*task, *owner, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "claimed %s by %s\n", *task, *owner)
		return 0

	case "complete":
		flags := flag.NewFlagSet("complete", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		task := flags.String("task", "", "task ID")
		owner := flags.String("owner", "", "agent owner")
		commit := flags.String("commit", "", "full local Git commit SHA")
		validation := flags.String("validation", "", "validation evidence")
		handoff := flags.String("handoff", "", "handoff summary")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *commit == "" || *validation == "" || *handoff == "" {
			fmt.Fprintln(stderr, "commit, validation, and handoff are required")
			return 2
		}
		if *project == "" || *delivery == "" || *task == "" || *owner == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "project, delivery, task, and owner are required")
			return 2
		}
		evidence := control.Completion{Commit: *commit, Validation: []string{*validation}, Handoff: *handoff}
		if err := control.NewStore(*project).Complete(*task, *owner, evidence, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "completed %s\n", *task)
		return 0

	case "context":
		flags := flag.NewFlagSet("context", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		task := flags.String("task", "", "task ID")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *project == "" || *task == "" {
			fmt.Fprintln(stderr, "project and task are required")
			return 2
		}
		context, err := control.NewStore(*project).Context(*task)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return writeJSON(context, stdout, stderr)

	case "decide":
		flags := flag.NewFlagSet("decide", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		id := flags.String("id", "", "decision ID")
		task := flags.String("task", "", "task ID")
		original := flags.String("original", "", "original design")
		problem := flags.String("problem", "", "discovered problem")
		choice := flags.String("choice", "", "chosen resolution")
		needsApproval := flags.Bool("needs-approval", false, "mark decision for human approval")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *project == "" || *id == "" || *task == "" || *original == "" || *problem == "" || *choice == "" {
			fmt.Fprintln(stderr, "project, id, task, original, problem, and choice are required")
			return 2
		}
		decision := control.Decision{ID: *id, TaskID: *task, Original: *original, Problem: *problem, Choice: *choice, NeedsApproval: *needsApproval}
		if err := control.NewStore(*project).AddDecision(decision); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "recorded decision %s\n", *id)
		return 0

	case "skip":
		flags := flag.NewFlagSet("skip", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		task := flags.String("task", "", "task ID")
		reason := flags.String("reason", "", "reason the task is unnecessary")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *project == "" || *delivery == "" || *task == "" || *reason == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "project, delivery, task, and reason are required")
			return 2
		}
		if err := control.NewStore(*project).Skip(*task, *reason, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "skipped %s\n", *task)
		return 0

	case "status":
		flags := flag.NewFlagSet("status", flag.ContinueOnError)
		flags.SetOutput(stderr)
		delivery := flags.String("delivery", "", "path to delivery JSON")
		project := flags.String("project", "", "override path to project JSON")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *delivery == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "usage: coordctl status --delivery <path> [--project <path>]")
			return 2
		}
		status, err := control.ReadDeliveryStatus(*delivery, *project)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return writeJSON(status, stdout, stderr)

	case "summary":
		flags := flag.NewFlagSet("summary", flag.ContinueOnError)
		flags.SetOutput(stderr)
		project := flags.String("project", "", "path to project JSON")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *project == "" {
			fmt.Fprintln(stderr, "project is required")
			return 2
		}
		summary, err := control.NewStore(*project).Summary()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return writeJSON(summary, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func writeJSON(value any, stdout, stderr io.Writer) int {
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
