-- Two sh steps and an output.
return {
  pipeline = {
    description = "Two sh steps and an output. `mill run examples/hello.mmd | jq .greeting`",
    outputs = { greeting = "${{ nodes.greet.item }}" },
  },
  nodes = {
    who = { uses = "sh", with = { run = [[echo '{"name":"mill"}']] } },
    greet = { uses = "sh", with = { run = [[jq -c '"hello, " + .name']] } },
  },
}
