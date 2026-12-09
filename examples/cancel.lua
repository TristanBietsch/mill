-- An agent whose child process sleeps: the Ctrl-C test fixture.
return {
  pipeline = {
    description = "An agent whose child process sleeps. This is the Ctrl-C test fixture (run_cancel.txtar, TestLocal_CancelNeverFailed): cancelling the run must leave no child behind.",
    inputs = {
      secs = { type = "number", default = 317, description = "How long the agent's child sleeps" },
      pidfile = { type = "string", default = "/tmp/mill-cancel.pid", description = "File the child's pid is written to" },
    },
  },
  nodes = {
    nap = {
      uses = "agent",
      with = { agent = "echo", prompt = "@echo:spawn-child ${{ inputs.secs }} ${{ inputs.pidfile }}" },
    },
  },
}
