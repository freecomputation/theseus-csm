module github.com/freecomputation/theseus-csm/integration

go 1.23

require (
	github.com/freecomputation/theseus-ccm v0.0.0
	github.com/freecomputation/theseus-csm v0.0.0
)

replace github.com/freecomputation/theseus-ccm => ../../theseus-ccm

replace github.com/freecomputation/theseus-csm => ..
