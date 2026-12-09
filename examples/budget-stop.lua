-- A run stopped by its token budget.
return {
  pipeline = {
    description = "A run stopped by its token budget. The echo test agent reports more than 10 tokens, so the run stops with M4101 and exits 9.",
    budget = { max_tokens = 10 },
  },
  nodes = {
    ask = {
      uses = "agent",
      with = {
        agent = "echo",
        prompt = "a prompt that is longer than ten bytes, so the echo agent reports more than ten tokens",
      },
    },
  },
}
