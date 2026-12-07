-- Budget as a whole number; retry.on as one string.
return {
  pipeline = { budget = { max_tokens = 500000 } },
  nodes = {
    fetch = {
      uses = "sh",
      with = { run = "curl -sS https://example.com" },
      retry = { max = 0, backoff = "fixed(1s)", on = "exit:7" },
    },
  },
}
