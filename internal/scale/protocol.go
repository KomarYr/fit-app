package scale

// Service ID
type ID string

var (
	// Auth service (0xFE95) characteristic UUIDs

	// "0010"
	UPNP ID = "0010" // client → device commands
	// "0019"
	AVDTP ID = "0019" // bidirectional auth data

	// Encrypted command channel (post-login)
	// "001b"
	CMTP ID = "001b" // device → app encrypted
)

var (
	// Commands written to UPNP (4-byte little-endian opcode)
	cmdLogin = []byte{0x24, 0x00, 0x00, 0x00}

	// Framing headers written to AVDTP || 3B Fixed || 1B Type || 2B Frame Count LE ||
	cmdSendKey  = []byte{0x00, 0x00, 0x00, 0x0b, 0x01, 0x00}
	cmdSendInfo = []byte{0x00, 0x00, 0x00, 0x0a, 0x02, 0x00}

	// Receiver requests
	rcvRdy = []byte{0x00, 0x00, 0x01, 0x01}
	rcvOk  = []byte{0x00, 0x00, 0x01, 0x00}

	// Auth result codes (on UPNP)
	cfmLoginOk = []byte{0x21, 0x00, 0x00, 0x00}
)
