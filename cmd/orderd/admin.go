package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/a5c/order/internal/config"
	"github.com/a5c/order/internal/secrets"
	"github.com/a5c/order/internal/selfbackup"
	"github.com/a5c/order/internal/storage"
	"github.com/a5c/order/internal/version"
)

func initAdmin(args []string) error {
	fs := flag.NewFlagSet("init-admin", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "controller data directory")
	username := fs.String("username", "", "admin username")
	password := fs.String("password", "", "admin password (prefer --password-file)")
	passwordFile := fs.String("password-file", "", "file containing the admin password")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %s", errUsage, err.Error())
	}
	if *username == "" {
		return fmt.Errorf("%w: --username is required", errUsage)
	}
	pass, err := readPassword(*password, *passwordFile, "ORDER_ADMIN_PASSWORD")
	if err != nil {
		return err
	}
	dir, cfg, err := loadConfig(*dataDir)
	if err != nil {
		return err
	}
	st, err := storage.Open(context.Background(), config.DBPath(dir), cfg.ControllerName)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.CreateUser(context.Background(), *username, pass); err != nil {
		return err
	}
	fmt.Printf("created admin %s\n", *username)
	return nil
}

func enrollToken(args []string) error {
	fs := flag.NewFlagSet("enroll-token", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "controller data directory")
	label := fs.String("label", "", "token label")
	ttl := fs.Duration("ttl", 7*24*time.Hour, "token lifetime")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %s", errUsage, err.Error())
	}
	dir, cfg, err := loadConfig(*dataDir)
	if err != nil {
		return err
	}
	st, err := storage.Open(context.Background(), config.DBPath(dir), cfg.ControllerName)
	if err != nil {
		return err
	}
	defer st.Close()
	tok, err := st.CreateEnrollmentToken(context.Background(), *label, *ttl)
	if err != nil {
		return err
	}
	fmt.Println(tok.Token)
	fmt.Fprintf(os.Stderr, "expires %s\n", tok.ExpiresAt.Format(time.RFC3339))
	return nil
}

func selfBackup(args []string) error {
	fs := flag.NewFlagSet("self-backup", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "controller data directory")
	output := fs.String("output", "", "destination .age file")
	passFile := fs.String("passphrase-file", "", "file containing the backup passphrase")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %s", errUsage, err.Error())
	}
	if *output == "" {
		return fmt.Errorf("%w: --output is required", errUsage)
	}
	pass := os.Getenv("ORDER_BACKUP_PASSPHRASE")
	if *passFile != "" {
		p, err := readSecretFile(*passFile)
		if err != nil {
			return err
		}
		pass = p
	}
	if pass == "" {
		return fmt.Errorf("%w: set --passphrase-file or ORDER_BACKUP_PASSPHRASE", errUsage)
	}
	dir, cfg, err := loadConfig(*dataDir)
	if err != nil {
		return err
	}
	if _, err := secrets.Open(dir); err != nil {
		return err
	}
	st, err := storage.Open(context.Background(), config.DBPath(dir), cfg.ControllerName)
	if err != nil {
		return err
	}
	defer st.Close()
	res, err := selfbackup.Create(context.Background(), st, dir, *output, pass, version.Version, 0)
	if err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d files)\n", res.Path, len(res.Manifest.Files))
	return nil
}

func vaultSet(args []string) error {
	fs := flag.NewFlagSet("vault-set", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "controller data directory")
	name := fs.String("name", "", "secret name")
	valueFile := fs.String("value-file", "", "file containing the secret value")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %s", errUsage, err.Error())
	}
	if *name == "" || *valueFile == "" {
		return fmt.Errorf("%w: --name and --value-file are required", errUsage)
	}
	value, err := readSecretFile(*valueFile)
	if err != nil {
		return err
	}
	dir, _, err := loadConfig(*dataDir)
	if err != nil {
		return err
	}
	v, err := secrets.Open(dir)
	if err != nil {
		return err
	}
	if err := v.Set(*name, value); err != nil {
		return err
	}
	fmt.Printf("stored secret://%s\n", *name)
	return nil
}

func vaultList(args []string) error {
	fs := flag.NewFlagSet("vault-list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "controller data directory")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %s", errUsage, err.Error())
	}
	dir, _, err := loadConfig(*dataDir)
	if err != nil {
		return err
	}
	v, err := secrets.Open(dir)
	if err != nil {
		return err
	}
	names, err := v.Names()
	if err != nil {
		return err
	}
	for _, n := range names {
		fmt.Println(n)
	}
	return nil
}
