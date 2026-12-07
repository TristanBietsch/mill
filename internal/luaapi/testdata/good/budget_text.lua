-- Budget as text; retry.on as a list.
return {
  pipeline = { budget = { max_tokens = "2m" } },
  nodes = {
    call = {
      uses = "agent",
      with = { prompt = "Hi" },
      retry = { max = 20, backoff = "linear(2s, +2s, max 1m)", on = { "exit:7", "class:rate_limited", "code:M4201" } },
    },
  },
}
