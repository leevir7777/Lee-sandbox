package main

import (
	"fmt"
	"os"

	"github.com/leevir7777/Lee-sandbox/internal/claudeinject/worker"
)

// workerCommand is the `lee-sandbox worker` entry point. The split SDK spawns
// this as its execution peer: the worker bridge token arrives on fd 3, the
// grant JSON via CS_WORKER_GRANT, and the split-sdk-candidate/2 protocol runs
// over stdin/stdout. It is the Lee-sandbox equivalent of Code Sandbox's
// code-sandbox-guestd.
func workerCommand() int {
	// fd 3 is the worker bridge pipe the split SDK writes the grant token to
	// (spawnWorkerBridge passes stdio ["pipe","pipe","pipe","pipe"]).
	const grantFD = uintptr(3)

	if err := worker.Run(grantFD, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		return 1
	}
	return 0
}
