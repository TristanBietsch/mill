-- The spec of each node in demo.mmd. Start and done are terminals: no spec.
return {
  pipeline = {
    description = "Make three items, branch on each one, print them all as JSONL. Shows a start, a diamond and the live diagram of mill run.",
    inputs = {
      pause = { type = "number", default = 1, description = "Seconds the first step waits, so the diagram has time to show it working" },
    },
  },
  nodes = {
    gen = {
      uses = "sh",
      with = { run = [[sleep ${{ inputs.pause }}; printf '{"n":1}\n{"n":2}\n{"n":3}\n']] },
    },
    big = { uses = "if", with = { cond = "${{ item.n > 1 }}" } },
    keep = { uses = "map", with = { expr = { n = "${{ item.n }}", kept = true } } },
    note = { uses = "map", with = { expr = { n = "${{ item.n }}", kept = false } } },
    print = { uses = "stdout" },
  },
}
