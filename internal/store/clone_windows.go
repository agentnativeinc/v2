package store

// copyReason is empty: NTFS can't share blocks, so on most Windows disks every restore copies.
const copyReason = ""

// Clone copies src to dst. NTFS has no block cloning, so a restored file takes its own space,
// as on ext4. ReFS (a Dev Drive) can clone with FSCTL_DUPLICATE_EXTENTS_TO_FILE; that is left
// for later, behind the same fallback to a real copy.
func Clone(src, dst string) error {
	return copyFile(src, dst)
}
