package store

// copyReason is empty: NTFS can't share blocks, so every restore copies, not only one from another disk.
const copyReason = ""

// Clone copies src to dst, as on ext4: NTFS has no block cloning.
func Clone(src, dst string) error {
	return copyFile(src, dst)
}
