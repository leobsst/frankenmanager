package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/ui"
)

func newEncryptionCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "encryption",
		Short: i18n.T("Manage the encryption of the passwords kept in db.sqlite."),
		Long: i18n.T(`Manage the encryption of the passwords kept in db.sqlite.

The passwords and secrets of the configuration are encrypted, with a key kept
out of the data directory: in the keychain of your session, or in a file only
you can read where there is none. A copy of db.sqlite tells nothing without it.

To move the data directory to another machine, export the key and import it
there. Before going back to an earlier release, put the passwords back in clear.

Examples:
    frankenmanager encryption status
    frankenmanager encryption export-key
    frankenmanager encryption import-key    # Asks for the key
    frankenmanager encryption decrypt       # Before installing an earlier release`),
		Args: noArgs,
		RunE: func(*cobra.Command, []string) error { return a.encryptionStatus() },
	}
	sub := func(use, short string, run func() error) {
		cmd.AddCommand(&cobra.Command{
			Use: use, Short: short, Args: noArgs,
			RunE: func(*cobra.Command, []string) error { return run() },
		})
	}
	sub("status", i18n.T("Show what is encrypted and where the key is."), a.encryptionStatus)
	sub("export-key", i18n.T("Print the encryption key, to import it on another machine."), a.encryptionExport)
	sub("import-key", i18n.T("Keep an encryption key exported from another machine."), a.encryptionImport)
	sub("decrypt", i18n.T("Put the passwords back in clear, for an earlier release."), a.encryptionDecrypt)
	sub("encrypt", i18n.T("Encrypt the passwords again after 'decrypt'."), a.encryptionEncrypt)
	sub("reset", i18n.T("Forget the passwords that cannot be decrypted, when the key is lost."), a.encryptionReset)
	return cmd
}

func (a *app) reportLeftovers(files []string) {
	if len(files) > 0 {
		a.log.Warning(i18n.Tf("The former configuration still holds passwords in clear: delete it once you no longer need it (%s).",
			strings.Join(files, ", ")))
	}
}

func (a *app) encryptionStatus() error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	st, err := env.Encryption(dir)
	if err != nil {
		return err
	}
	state := i18n.T("on")
	if st.Off {
		state = i18n.T("off")
	}
	place := st.Place
	if place == "" {
		place = "-"
	}
	a.con.PrintTable(ui.Table{Title: i18n.T("Encryption of the passwords"), Columns: []ui.Column{
		{Header: i18n.T("Setting"), Color: ui.Cyan}, {Header: i18n.T("Value")},
	}, Rows: [][]string{
		{i18n.T("Encryption"), state},
		{i18n.T("Key"), place},
		{i18n.T("Encrypted"), fmt.Sprint(st.Encrypted)},
		{i18n.T("In clear"), fmt.Sprint(len(st.Clear))},
	}})
	if len(st.Clear) > 0 {
		a.log.Warning(i18n.Tf("In clear: %s", strings.Join(st.Clear, ", ")))
	}
	a.reportLeftovers(st.Leftovers)
	if len(st.Locked) > 0 {
		a.log.Error(i18n.Tf("Cannot be decrypted: %s", strings.Join(st.Locked, ", ")))
	}
	return st.Err
}

// openVault returns the vault of the data directory.
func (a *app) openVault() (*vault.Vault, *store.Store, error) {
	dir, _, err := a.prepare()
	if err != nil {
		return nil, nil, err
	}
	s, err := a.openStore(dir)
	if err != nil {
		return nil, nil, err
	}
	return vault.New(s), s, nil
}

func (a *app) encryptionExport() (err error) {
	v, s, err := a.openVault()
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	id, err := v.KeyID()
	if err != nil {
		return err
	}
	if id == "" {
		return i18n.NewError("Nothing is encrypted yet: there is no key to export.")
	}
	key, err := v.Key()
	if err != nil {
		return &vault.LockedError{Err: err}
	}
	// Apart from the key, which may be redirected
	fmt.Fprintln(a.errOut, i18n.T("This key decrypts the passwords of db.sqlite: keep it as you would keep them."))
	fmt.Fprintln(a.out, base64.StdEncoding.EncodeToString(key))
	return nil
}

func (a *app) encryptionImport() (err error) {
	v, s, err := a.openVault()
	if err != nil {
		return err
	}
	defer closeStore(s, &err)
	fmt.Fprint(a.errOut, i18n.T("Encryption key: "))
	text, err := a.deps.ReadPassword()
	fmt.Fprintln(a.errOut)
	if err != nil {
		return err
	}
	// Nothing for one that is not base64: refused as not the right one
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	place, err := v.Import(key)
	if err != nil {
		return err
	}
	a.log.Success(i18n.Tf("Key imported: %s", place))
	return nil
}

func (a *app) encryptionDecrypt() error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	if err := env.Decrypt(dir); err != nil {
		return err
	}
	a.log.Success(i18n.T("The passwords of db.sqlite are in clear."))
	a.log.Info(i18n.T("They stay so until 'frankenmanager encryption encrypt'."))
	return nil
}

func (a *app) encryptionEncrypt() error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	if err := env.Encrypt(dir); err != nil {
		return err
	}
	a.log.Success(i18n.T("The passwords of db.sqlite are encrypted."))
	return nil
}

func (a *app) encryptionReset() error {
	dir, _, err := a.prepare()
	if err != nil {
		return err
	}
	st, err := env.Encryption(dir)
	if err != nil {
		return err
	}
	if st.Err == nil {
		a.log.Info(i18n.T("Every password can be decrypted: nothing to forget."))
		return nil
	}
	if len(st.Locked) > 0 {
		a.log.Warning(i18n.Tf("These passwords will be forgotten: %s", strings.Join(st.Locked, ", ")))
	}
	a.log.Warning(i18n.T("The database servers keep theirs: you will have to set it again with " +
		"'frankenmanager configuration set'. If the key still exists, import it instead."))
	ok, err := a.confirm(i18n.T("Do you want to proceed?"))
	if errors.Is(err, errAborted) {
		fmt.Fprintln(a.errOut)
		fmt.Fprintln(a.errOut, i18n.T("Aborted!"))
		return exitError(1)
	}
	if err != nil {
		return err
	}
	if !ok {
		a.log.Info(i18n.T("Reset cancelled."))
		return nil
	}
	if err := env.ForgetLocked(dir); err != nil {
		return err
	}
	a.log.Success(i18n.T("The next passwords are encrypted with a new key."))
	return nil
}
