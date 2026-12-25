package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/locodarwin/opensim-terrain/internal/account"
	"github.com/locodarwin/opensim-terrain/internal/server"
)

// accounts does what the command line asks with the accounts. A running app
// notices by itself.
func accounts(data string, args []string) error {
	usage := errors.New("usage: opensim-terrain [-data folder] account list | add <name> | password <name> | remove <name>")
	if args[0] != "account" || len(args) < 2 || (args[1] == "list") != (len(args) == 2) || len(args) > 3 {
		return usage
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	book, err := account.Open(data)
	if err != nil {
		return err
	}
	name := args[len(args)-1]
	switch args[1] {
	case "list":
		list, err := book.List()
		for _, a := range list {
			fmt.Printf("%s, since %s, maps in %s\n", a.Name, a.Created.Format("2 January 2006"), server.Folder(data, &a))
		}
		if len(list) == 0 && err == nil {
			fmt.Println("There are no accounts: everyone shares the same maps.")
		}
		return err
	case "add":
		password := newPassword()
		a, err := book.Add(name, password)
		if err != nil {
			return err
		}
		fmt.Printf("Added %s with the password %s\nThey can change it after signing in.\n", a.Name, password)
		if a.First {
			fmt.Println("This is the first account, so it has the maps that were here already. From now on everyone has to sign in.")
		}
	case "password":
		password := newPassword()
		if err := book.SetPassword(name, password); err != nil {
			return err
		}
		fmt.Printf("%s has the password %s now and is signed out everywhere.\n", name, password)
	case "remove":
		a, err := book.Remove(name)
		if err != nil {
			return err
		}
		fmt.Printf("%s can't sign in any more. Their maps are still in %s\n", a.Name, server.Folder(data, a))
		if left, err := book.List(); err == nil && len(left) == 0 {
			fmt.Printf("There are no accounts now: everyone shares the maps in %s\n", data)
		}
	default:
		return usage
	}
	return nil
}

// newPassword makes a password that is easy to type.
func newPassword() string {
	text := strings.ToLower(rand.Text())
	return text[:5] + "-" + text[5:10] + "-" + text[10:15] + "-" + text[15:20]
}
