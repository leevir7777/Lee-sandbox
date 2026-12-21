// Command sbx manages sandboxes from the command line. It is a thin front to
// the sbx package: every command is one operation on the service.
//
//	sbx egress add <vless link> [--name name]   record an egress
//	sbx egress list                            list egresses
//	sbx create <name> --egress <id>            create a sandbox
//	sbx list                                   list sandboxes
//	sbx start|stop|delete <id|name>            lifecycle
//	sbx browser <id|name>                      open the sandbox's browser
//	sbx ssh <id|name> [--print]                enter the sandbox over SSH
//	sbx shell <id|name>                        open a shell in the sandbox
//	sbx claude <id|name>                       start Claude Code in the sandbox
//	sbx serve [--port N]                       serve the workbench until interrupted
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/sbx"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		message := err.Error()
		if !strings.HasPrefix(message, "sbx: ") {
			message = "sbx: " + message
		}
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
}

func logf(s string) { fmt.Println(s) }

// takeOption pulls "--name value" or "--name=value" out of args wherever it
// stands and returns its value with the arguments that are left.
func takeOption(args []string, name string) (value string, rest []string) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == name && i+1 < len(args):
			value = args[i+1]
			i++
		case strings.HasPrefix(args[i], name+"="):
			value = strings.TrimPrefix(args[i], name+"=")
		default:
			rest = append(rest, args[i])
		}
	}
	return value, rest
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "egress":
		return runEgress(args[1:])
	case "serve":
		return runServe(args[1:])
	case "help", "-h", "--help":
		return usage()
	}
	svc, err := sbx.Open()
	if err != nil {
		return err
	}
	defer svc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	switch args[0] {
	case "create":
		// The egress flag is accepted before or after the name.
		egress, positional := takeOption(args[1:], "--egress")
		if len(positional) != 1 || egress == "" {
			return fmt.Errorf("usage: sbx create <name> --egress <id>")
		}
		sb, err := svc.Create(ctx, positional[0], egress, logf)
		if err != nil {
			return err
		}
		fmt.Printf("id: %s\n", sb.ID)
		return nil
	case "list", "ls":
		return list(svc)
	case "start", "stop", "delete", "browser":
		if len(args) != 2 {
			return fmt.Errorf("usage: sbx %s <id|name>", args[0])
		}
		switch args[0] {
		case "start":
			return svc.Start(ctx, args[1], logf)
		case "stop":
			return svc.Stop(ctx, args[1], logf)
		case "delete":
			return svc.Delete(ctx, args[1], logf)
		default:
			ports, err := svc.OpenBrowser(ctx, args[1], logf)
			if err == nil {
				fmt.Printf("debug port: %d\n", ports.Debug)
			}
			return err
		}
	case "ssh":
		printOnly, positional := takeFlag(args[1:], "--print")
		if len(positional) != 1 {
			return fmt.Errorf("usage: sbx ssh <id|name> [--print]")
		}
		access, err := svc.SSHAccess(positional[0])
		if err != nil {
			return err
		}
		if printOnly {
			fmt.Println(access.Command)
			return nil
		}
		return svc.Runtime().SSH(access).Run()
	case "shell":
		if len(args) != 2 {
			return fmt.Errorf("usage: sbx shell <id|name>")
		}
		sb, err := svc.Sandbox(args[1])
		if err != nil {
			return err
		}
		return svc.Runtime().Shell(sb).Run()
	case "claude":
		if len(args) != 2 {
			return fmt.Errorf("usage: sbx claude <id|name>")
		}
		sb, err := svc.Sandbox(args[1])
		if err != nil {
			return err
		}
		return svc.Runtime().Claude(sb).Run()
	}
	return usage()
}

// takeFlag reports whether a valueless flag such as "--print" is among args,
// and returns the arguments that are left.
func takeFlag(args []string, name string) (present bool, rest []string) {
	for _, a := range args {
		if a == name {
			present = true
			continue
		}
		rest = append(rest, a)
	}
	return present, rest
}

// runServe opens the workbench on a loopback port and serves it until the
// process is interrupted.
func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", 0, "port to listen on; a free one by default")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: sbx serve [--port N]")
	}
	svc, err := sbx.Open()
	if err != nil {
		return err
	}
	defer svc.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	srv := sbx.NewServer(svc)
	errc := make(chan error, 1)
	go func() {
		errc <- srv.ListenAndServe(*port, func(url string) {
			fmt.Printf("workbench: %s (Ctrl+C to stop)\n", url)
		})
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		fmt.Println("workbench: stopped")
		return nil
	}
}

func runEgress(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: sbx egress add <vless link> [--name name] | sbx egress list")
	}
	svc, err := sbx.Open()
	if err != nil {
		return err
	}
	defer svc.Close()
	switch args[0] {
	case "add":
		// "-" names standard input as the link source. The flag package stops
		// at the first non-flag argument, so it is taken out before parsing.
		rest := args[1:]
		link := ""
		for i, a := range rest {
			if a == "-" {
				link, rest = "-", append(rest[:i:i], rest[i+1:]...)
				break
			}
		}
		fs := flag.NewFlagSet("egress add", flag.ContinueOnError)
		name := fs.String("name", "", "name of the egress; the link's label by default")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if link == "" && fs.NArg() == 1 {
			link = fs.Arg(0)
		}
		if link == "-" {
			// A share link carries characters every shell treats specially;
			// reading it from standard input keeps it intact.
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return err
			}
			link = strings.TrimSpace(string(data))
		}
		if link == "" || fs.NArg() > 1 {
			return fmt.Errorf("usage: sbx egress add <vless link|-> [--name name]")
		}
		e, err := svc.AddEgress(*name, link)
		if err != nil {
			return err
		}
		fmt.Printf("id: %s  name: %s\n", e.ID, e.Name)
		return nil
	case "check":
		if len(args) != 2 {
			return fmt.Errorf("usage: sbx egress check <id>")
		}
		result, err := svc.CheckEgress(context.Background(), args[1])
		if err != nil {
			return err
		}
		if !result.OK {
			fmt.Printf("egress %s is not reachable: %s\n", args[1], result.Error)
			os.Exit(2)
		}
		fmt.Printf("%s  %s %s %s  %s  %s\n", result.IP, result.Country, result.Region, result.City, result.Timezone, result.Organization)
		return nil
	case "list", "ls":
		items, err := svc.ListEgresses()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tCREATED")
		for _, e := range items {
			fmt.Fprintf(w, "%s\t%s\t%s\n", e.ID, e.Name, e.CreatedAt)
		}
		return w.Flush()
	}
	return fmt.Errorf("unknown egress command %q", args[0])
}

func list(svc *sbx.Service) error {
	items, err := svc.List()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tSTATUS\tEGRESS\tERROR")
	for _, sb := range items {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", sb.ID, sb.Name, sb.Status, sb.EgressLabel, sb.LastError)
	}
	return w.Flush()
}

func usage() error {
	_, err := fmt.Fprintln(os.Stderr, strings.TrimSpace(`
Usage: sbx <command> [arguments]

  egress add <vless link> [--name name]   record an egress
  egress list                            list egresses
  create <name> --egress <id>            create a sandbox
  list                                   list sandboxes
  start|stop|delete <id|name>            start, stop or delete a sandbox
  browser <id|name>                      open the sandbox's browser
  ssh <id|name> [--print]                enter the sandbox over SSH
  shell <id|name>                        open a shell in the sandbox
  claude <id|name>                       start Claude Code in the sandbox
  serve [--port N]                       serve the workbench until interrupted`)+"\n")
	return err
}
