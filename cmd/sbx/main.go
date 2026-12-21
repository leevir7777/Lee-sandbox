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
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/leevir7777/Lee-sandbox/internal/sbx"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sbx:", err)
		os.Exit(1)
	}
}

func logf(s string) { fmt.Println(s) }

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "egress":
		return runEgress(args[1:])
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
		fs := flag.NewFlagSet("create", flag.ContinueOnError)
		egress := fs.String("egress", "", "id of the egress to route the sandbox through")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 || *egress == "" {
			return fmt.Errorf("usage: sbx create <name> --egress <id>")
		}
		sb, err := svc.Create(ctx, fs.Arg(0), *egress, logf)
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
		fs := flag.NewFlagSet("ssh", flag.ContinueOnError)
		print := fs.Bool("print", false, "print the ssh command instead of running it")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: sbx ssh <id|name>")
		}
		access, err := svc.SSHAccess(fs.Arg(0))
		if err != nil {
			return err
		}
		if *print {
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
	}
	return usage()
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
		fs := flag.NewFlagSet("egress add", flag.ContinueOnError)
		name := fs.String("name", "", "name of the egress; the link's label by default")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: sbx egress add <vless link> [--name name]")
		}
		e, err := svc.AddEgress(*name, fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Printf("id: %s  name: %s\n", e.ID, e.Name)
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
  shell <id|name>                        open a shell in the sandbox`)+"\n")
	return err
}
