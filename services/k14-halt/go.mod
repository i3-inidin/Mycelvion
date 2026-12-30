module github.com/i3-inidin/Mycelvion/services/k14-halt

go 1.27.0

// Only post-quantum TLS in this process (guideline 7.6).
godebug (
	tlsauth=pq
	tlskex=pq
)

require github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0

replace github.com/i3-inidin/Mycelvion/libs/go-wire => ../../libs/go-wire
