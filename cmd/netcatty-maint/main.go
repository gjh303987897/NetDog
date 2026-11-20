// netcatty-maint runs local repository maintenance; it never calls GitHub APIs.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"netcatty/internal/buildguard"
	"netcatty/internal/maintenance"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: netcatty-maint check-native | package [mygo build options] | set-version VERSION | issue-format | spam-comment")
	}
	switch args[0] {
	case "set-version":
		if len(args) != 2 {
			return fmt.Errorf("usage: netcatty-maint set-version VERSION")
		}
		return maintenance.SetVersion(".", args[1])
	case "check-native":
		if err := maintenance.CheckNative("."); err != nil {
			return err
		}
		fmt.Println("Native source, MyGo configuration and workflow references verified.")
		return nil
	case "package":
		if err := maintenance.CheckNative("."); err != nil {
			return err
		}
		limits, err := buildguard.FromEnv()
		if err != nil {
			return err
		}
		ctx, finish, err := limits.Start(context.Background(), ".")
		if err != nil {
			return err
		}
		defer finish()
		work, err := buildguard.Temp(".")
		if err != nil {
			return err
		}
		defer os.RemoveAll(work)
		fmt.Printf("Packaging with %d Go jobs and a %s time limit.\n", limits.Jobs, limits.Timeout)
		command := buildguard.Command(ctx, "mygo", append([]string{"build"}, args[1:]...)...)
		command.Env = limits.Env(os.Environ(), maintenance.NativeGoFlags(os.Getenv("GOFLAGS")), work)
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		return buildguard.Result(ctx, command.Run())
	case "issue-format", "spam-comment":
		path := os.Getenv("GITHUB_EVENT_PATH")
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open GITHUB_EVENT_PATH: %w", err)
		}
		defer file.Close()
		var event maintenance.Event
		if err := json.NewDecoder(io.LimitReader(file, 4<<20)).Decode(&event); err != nil {
			return err
		}
		var result any = maintenance.ValidateIssue(event)
		if args[0] == "spam-comment" {
			result = maintenance.DetectSpam(event)
		}
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if output := os.Getenv("GITHUB_OUTPUT"); output != "" {
			file, err := os.OpenFile(output, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			defer file.Close()
			_, err = fmt.Fprintf(file, "result=%s\n", data)
			return err
		}
		fmt.Println(string(data))
		return nil
	default:
		return fmt.Errorf("unknown maintenance command %q", args[0])
	}
}
