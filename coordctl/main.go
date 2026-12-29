package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_control"
	"example.com/agent_delivery_kit/coordctl/internal/delivery_dashboard"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: coordctl <claim|complete|context|dashboard|decide|delivery-update|job-init|skip|status|summary|task-add> [flags]")
		return 2
	}

	switch args[0] {
	case "dashboard":
		return runDashboard(args[1:], stdout, stderr)
	case "delivery-update":
		flags := flag.NewFlagSet("delivery-update", flag.ContinueOnError)
		flags.SetOutput(stderr)
		delivery := flags.String("delivery", "", "path to delivery JSON")
		patchPath := flags.String("patch", "", "path to JSON merge patch")
		activityPath := flags.String("activity-file", "", "path to one stage activity JSON object")
		correction := flags.String("correction", "", "existing correction ID to record")
		commit := flags.String("commit", "", "full local correction commit SHA")
		pushEvidence := flags.String("push-evidence", "", "verified push result JSON, relative to delivery")
		expected := flags.String("expected-sha256", "", "SHA-256 of the read snapshot, or absent for creation")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *delivery == "" || *expected == "" || flags.NArg() != 0 ||
			(*patchPath == "" && (*correction == "" || *commit == "" || *activityPath != "")) ||
			(*patchPath != "" && (*correction != "" || *commit != "" || *pushEvidence != "")) {
			fmt.Fprintln(stderr, "usage: coordctl delivery-update --delivery <path> --expected-sha256 <digest|absent> (--patch <path> [--activity-file <path>] | --correction <id> --commit <sha> [--push-evidence <path>])")
			return 2
		}
		if *correction != "" {
			if err := delivery_control.UpdateDeliveryCorrection(*delivery, *correction, *commit, *pushEvidence, *expected); err != nil {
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
		var activity []byte
		if *activityPath != "" {
			activity, err = os.ReadFile(*activityPath)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if len(activity) == 0 {
				activity = []byte(" ")
			}
		}
		if err := delivery_control.UpdateDeliveryWithActivity(*delivery, patch, *expected, activity); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "updated delivery %s\n", *delivery)
		return 0

	case "job-init":
		flags := flag.NewFlagSet("job-init", flag.ContinueOnError)
		flags.SetOutput(stderr)
		delivery := flags.String("delivery", "", "path to delivery JSON")
		jobFile := flags.String("job-file", "", "path to the candidate task graph JSON")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *delivery == "" || *jobFile == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "usage: coordctl job-init --delivery <path> --job-file <path>")
			return 2
		}
		data, err := os.ReadFile(*jobFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		path, err := delivery_control.InitJob(*delivery, data)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "initialized task graph %s\n", path)
		return 0

	case "task-add":
		flags := flag.NewFlagSet("task-add", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		taskFile := flags.String("task-file", "", "path to one pending task JSON object")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *job == "" || *delivery == "" || *taskFile == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "job, delivery, and task-file are required")
			return 2
		}
		data, err := os.ReadFile(*taskFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		id, err := delivery_control.NewStore(*job).AddTask(*delivery, data)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "added pending task %s\n", id)
		return 0

	case "claim":
		flags := flag.NewFlagSet("claim", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		task := flags.String("task", "", "task ID")
		owner := flags.String("owner", "", "agent owner")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *job == "" || *delivery == "" || *task == "" || *owner == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "job, delivery, task, and owner are required")
			return 2
		}
		if err := delivery_control.NewStore(*job).Claim(*task, *owner, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "claimed %s by %s\n", *task, *owner)
		return 0

	case "complete":
		flags := flag.NewFlagSet("complete", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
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
		if *job == "" || *delivery == "" || *task == "" || *owner == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "job, delivery, task, and owner are required")
			return 2
		}
		evidence := delivery_control.Completion{Commit: *commit, Validation: []string{*validation}, Handoff: *handoff}
		if err := delivery_control.NewStore(*job).Complete(*task, *owner, evidence, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "completed %s\n", *task)
		return 0

	case "context":
		flags := flag.NewFlagSet("context", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
		task := flags.String("task", "", "task ID")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *job == "" || *task == "" {
			fmt.Fprintln(stderr, "job and task are required")
			return 2
		}
		context, err := delivery_control.NewStore(*job).Context(*task)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return writeJSON(context, stdout, stderr)

	case "decide":
		flags := flag.NewFlagSet("decide", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
		delivery := flags.String("delivery", "", "path to delivery JSON")
		id := flags.String("id", "", "decision ID")
		task := flags.String("task", "", "task ID")
		original := flags.String("original", "", "original design")
		problem := flags.String("problem", "", "discovered problem")
		choice := flags.String("choice", "", "chosen resolution")
		needsApproval := flags.Bool("needs-approval", false, "mark decision for human approval")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *job == "" || *delivery == "" || *id == "" || *task == "" || *original == "" || *problem == "" || *choice == "" {
			fmt.Fprintln(stderr, "job, delivery, id, task, original, problem, and choice are required")
			return 2
		}
		decision := delivery_control.Decision{ID: *id, TaskID: *task, Original: *original, Problem: *problem, Choice: *choice, NeedsApproval: *needsApproval}
		if err := delivery_control.NewStore(*job).AddDecision(decision, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "recorded decision %s\n", *id)
		return 0

	case "skip":
		flags := flag.NewFlagSet("skip", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
		delivery := flags.String("delivery", "", "path to the registered delivery JSON")
		task := flags.String("task", "", "task ID")
		reason := flags.String("reason", "", "reason the task is unnecessary")
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *job == "" || *delivery == "" || *task == "" || *reason == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "job, delivery, task, and reason are required")
			return 2
		}
		if err := delivery_control.NewStore(*job).Skip(*task, *reason, *delivery); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "skipped %s\n", *task)
		return 0

	case "status":
		flags := flag.NewFlagSet("status", flag.ContinueOnError)
		flags.SetOutput(stderr)
		delivery := flags.String("delivery", "", "path to delivery JSON")
		job := jobFlag(flags)
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *delivery == "" || flags.NArg() != 0 {
			fmt.Fprintln(stderr, "usage: coordctl status --delivery <path> [--job <path>]")
			return 2
		}
		status, err := delivery_control.ReadDeliveryStatus(*delivery, *job)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return writeJSON(status, stdout, stderr)

	case "summary":
		flags := flag.NewFlagSet("summary", flag.ContinueOnError)
		flags.SetOutput(stderr)
		job := jobFlag(flags)
		if err := flags.Parse(args[1:]); err != nil {
			return 2
		}
		if *job == "" {
			fmt.Fprintln(stderr, "job is required")
			return 2
		}
		summary, err := delivery_control.NewStore(*job).Summary()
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

func runDashboard(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("dashboard", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", "./workspaces", "workspace directory to scan")
	var extra []delivery_dashboard.Source
	flags.Func("delivery-dir", "add one requirement directory (repeatable)", func(value string) error {
		if value == "" {
			return fmt.Errorf("delivery directory is empty")
		}
		extra = append(extra, delivery_dashboard.Source{Kind: "requirement", Path: value})
		return nil
	})
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *root == "" {
		if err == flag.ErrHelp {
			return 0
		}
		fmt.Fprintln(stderr, "usage: coordctl dashboard [--root <directory>] [--delivery-dir <directory>]...")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sources := append([]delivery_dashboard.Source{{Kind: "workspace", Path: *root}}, extra...)
	if err := delivery_dashboard.Serve(ctx, sources, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func jobFlag(flags *flag.FlagSet) *string {
	job := flags.String("job", "", "path to task graph JSON")
	flags.StringVar(job, "project", "", "legacy alias for -job")
	return job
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
