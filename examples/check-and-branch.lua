-- Run a repo's tests and write one line about the result.
return {
  pipeline = {
    description = "Run a repo's tests and write one line about the result. Shows check (an exit code becomes a branch), port inputs, map and exec.",
    inputs = {
      repo = { type = "string", default = ".", description = "Directory to run the test command in" },
      test = { type = "string", default = "go test ./...", description = "The test command" },
    },
    outputs = { result = "${{ nodes.say.item }}" },
  },
  nodes = {
    test = { uses = "check", with = { dir = "${{ inputs.repo }}", sh = "${{ inputs.test }}" } },
    passed = { uses = "map", with = { expr = "tests pass in ${{ inputs.repo }}" } },
    failed = { uses = "map", with = { expr = "tests FAIL in ${{ inputs.repo }} (exit ${{ item.exit_code }})" } },
    say = { uses = "exec", io = "text", with = { argv = { "cat" } } },
  },
}
