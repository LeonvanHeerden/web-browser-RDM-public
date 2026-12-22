//go:build !windows

package main

// restoreTestDataPermissions is a no-op outside Windows: Unix test files stay owned by
// the test account and can be removed by t.TempDir.
func restoreTestDataPermissions(root string) {}
