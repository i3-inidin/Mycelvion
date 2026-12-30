module github.com/i3-inidin/Mycelvion/libs/go-checkpoint

go 1.27.0

require (
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
	github.com/transparency-dev/merkle v0.0.2
	golang.org/x/mod v0.44.0
)

replace (
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq => ../../libs/go-jose-pq
	github.com/i3-inidin/Mycelvion/libs/go-wire => ../../libs/go-wire
)
