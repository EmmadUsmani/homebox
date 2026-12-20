package confine

// usbSpikeDevice identifies one enumeration of a Samsung phone. The hostagent
// and QEMU independently verify that their rules apply to the same inode.
type usbSpikeDevice struct {
	Node    string
	Library string
	Device  uint64
	Inode   uint64
	Rdev    uint64
}
