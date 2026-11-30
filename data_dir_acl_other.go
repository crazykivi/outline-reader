//go:build !windows

package main

func validateNoReparsePoints(string) error {
	return nil
}

func validateDataDirACL(string) error {
	return nil
}
