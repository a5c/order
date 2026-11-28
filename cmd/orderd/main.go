package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

var errUsage = errors.New("usage")

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "orderd:", err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return serve(args)
	}
	switch args[0] {
	case "serve":
		return serve(args[1:])
	case "init-admin":
		return initAdmin(args[1:])
	case "enroll-token":
		return enrollToken(args[1:])
	case "self-backup":
		return selfBackup(args[1:])
	case "vault-set":
		return vaultSet(args[1:])
	case "vault-list":
		return vaultList(args[1:])
	case "version", "-version", "--version":
		fmt.Println("orderd", versionString())
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(os.Stdout, usageText)
		return nil
	default:
		return fmt.Errorf("%w\nunknown command %q\n%s", errUsage, args[0], usageText)
	}
}

func readPassword(flag, file, envName string) (string, error) {
	if file != "" {
		return readSecretFile(file)
	}
	if v := os.Getenv(envName); v != "" {
		return v, nil
	}
	if flag != "" {
		return flag, nil
	}
	return "", fmt.Errorf("%w: set --password-file or %s", errUsage, envName)
}

func readSecretFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(string(b), "\r\n")
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		s = strings.TrimRight(string(b[3:]), "\r\n")
	}
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("secret file %s is empty", path)
	}
	return s, nil
}

func stdout() io.Writer { return os.Stdout }

const usageText = `Order controller (orderd) ` + "" + `

Usage:
  orderd [serve] [--data-dir DIR] [--listen ADDR] [--http] [--tls]
  orderd init-admin --username NAME (--password-file FILE | --password PASS)
  orderd enroll-token [--label TEXT] [--ttl 168h]
  orderd self-backup --output FILE (--passphrase-file FILE)
  orderd vault-set --name NAME (--value-file FILE)
  orderd vault-list
  orderd version

With no command, orderd serves the dashboard. The default listener is
https://127.0.0.1:7443 with a self-signed certificate created on first run.
Plain HTTP (--http) is accepted only on a loopback address.

The data directory defaults to %ProgramData%\Order on Windows when that
folder is writable, and otherwise to order-data next to the executable.
Set ORDER_DATA_DIR to override it.
`
