package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/a5c/order/internal/selfbackup"
	"github.com/a5c/order/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "order-recover:", err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: order-recover verify|restore|version")
	}
	switch args[0] {
	case "verify":
		return verify(args[1:])
	case "restore":
		return restore(args[1:])
	case "version", "-version", "--version":
		fmt.Println("order-recover", version.Version)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func verify(args []string) error {
	bundle, pass, _, err := commonFlags("verify", args)
	if err != nil {
		return err
	}
	man, err := selfbackup.Verify(bundle, pass)
	if err != nil {
		return err
	}
	fmt.Printf("ok %s created %s version %s\n", man.Format, man.CreatedAt.Format(timeRFC3339), man.Version)
	for _, f := range man.Files {
		fmt.Printf("%s %s %d\n", f.SHA256, f.Name, f.Size)
	}
	return nil
}

func restore(args []string) error {
	bundle, pass, target, err := commonFlags("restore", args)
	if err != nil {
		return err
	}
	if target == "" {
		return errors.New("--target is required")
	}
	man, err := selfbackup.Restore(bundle, pass, target)
	if err != nil {
		return err
	}
	fmt.Printf("restored %s to %s\n", man.Format, target)
	fmt.Println("start orderd with --data-dir pointing at that directory")
	return nil
}

func commonFlags(name string, args []string) (bundle, pass, target string, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	b := fs.String("bundle", "", "age-encrypted self-backup")
	p := fs.String("passphrase-file", "", "file containing the backup passphrase")
	t := fs.String("target", "", "empty directory to restore into")
	if err := fs.Parse(args); err != nil {
		return "", "", "", err
	}
	if *b == "" {
		return "", "", "", errors.New("--bundle is required")
	}
	pass = os.Getenv("ORDER_BACKUP_PASSPHRASE")
	if *p != "" {
		raw, err := os.ReadFile(*p)
		if err != nil {
			return "", "", "", err
		}
		pass = strings.TrimRight(string(raw), "\r\n")
	}
	if strings.TrimSpace(pass) == "" {
		return "", "", "", errors.New("set --passphrase-file or ORDER_BACKUP_PASSPHRASE")
	}
	return *b, pass, *t, nil
}

const timeRFC3339 = "2006-01-02T15:04:05Z07:00"
