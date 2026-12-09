-- An agent that is rate limited once and answers on the next try.
return {
  pipeline = {
    description = "An agent that is rate limited once and answers on the next try. Shows the default retry policy, with no retry key.",
    outputs = { answer = "${{ nodes.ask.item }}" },
  },
  nodes = {
    ask = { uses = "agent", with = { agent = "echo", prompt = "@echo:rate-limit 1 1 say hi" } },
  },
}
