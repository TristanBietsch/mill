-- The smallest useful spec: two sh nodes and one output.
return {
  pipeline = { outputs = { greeting = "${{ nodes.greet.item }}" } },
  nodes = {
    who   = { uses = "sh", with = { run = "echo world" } },
    greet = { uses = "sh", with = { run = "sed 's/^/hello /'" } },
  },
}
