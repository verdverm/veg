package env

import (
	"github.com/verdverm/veg/schemas"
)

#GitRepo: Ref & {
	schemas.Veg
	#veg: env: {
		root: true // need to figure out what this really means, how it interacts with discovery & cli vs walking a CUE value to construct a giant dagger dag
		kind: "gitRepo"
	}

	$kind: "#gitRepo"
	url:   string
	ref?:   string

	name: string | *"\(url)@\(*ref | "HEAD")"

	// opts
	depth:                    int  | *1
	includeTags:              bool | *false
	keepGitDir:               bool | *true
	sshKnownHosts?:           string
	sshAuthSocket?:           #HostSocket
	httpAuthUsername?:        string
	httpAuthToken?:           #Secret
	httpAuthHeader?:          #Secret
	experimentalServiceHost?: #Service
}
