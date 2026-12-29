package embeddedsub

const (
	// PGSSegmentPCS is the type of a presentation composition segment.
	PGSSegmentPCS = 0x16

	pgsStateOffset      = 7
	pgsAcquisitionPoint = 0x40
	pgsEpochStart       = 0x80
)

// PGSDecoderReset reports whether a PGS presentation composition segment's
// payload starts an epoch or is an acquisition point. Its display set
// carries every palette and object it shows, so a decoder can start there;
// a normal one may place objects any earlier set of its epoch defined.
func PGSDecoderReset(pcs []byte) bool {
	return len(pcs) > pgsStateOffset && pcs[pgsStateOffset]&(pgsEpochStart|pgsAcquisitionPoint) != 0
}
