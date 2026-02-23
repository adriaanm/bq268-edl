// Package gpt parses GUID Partition Tables with correct total-sector computation.
// Bug fixed: total sectors = backup_lba + 1, never first_usable_lba + last_usable_lba.
package gpt
