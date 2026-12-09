-- Fetch two feeds, have an agent summarize them, append the summary to a notes file.
return {
  pipeline = {
    description = "Fetch two feeds, have an agent summarize them, append the summary to a notes file. Runs from cron (see examples/README.md).",
    inputs = {
      feed_a = { type = "string", default = "https://go.dev/blog/feed.atom", description = "First feed URL" },
      feed_b = { type = "string", default = "https://github.blog/feed/", description = "Second feed URL" },
      agent = { type = "string", default = "claude/haiku", description = "Agent (and model) that summarizes the feeds" },
      notes = { type = "string", default = "~/notes", description = "Folder brief.md is appended to" },
    },
    budget = { max_tokens = "100k" },
    outputs = { brief = "${{ nodes.append.item }}" },
  },
  nodes = {
    -- Feed URLs reach curl as arguments, never as shell syntax; each body is cut at 40 000 bytes.
    fetch = {
      uses = "exec",
      io = "text",
      with = {
        argv = {
          "sh",
          "-c",
          [[
for u in "$@"; do
  f=$(mktemp) || exit 1
  curl -fsSL --max-time 30 -o "$f" "$u" || { rm -f "$f"; exit 1; }
  head -c 40000 "$f"
  echo
  rm -f "$f"
done
]],
          "sh",
          "${{ inputs.feed_a }}",
          "${{ inputs.feed_b }}",
        },
      },
    },
    summarize = {
      uses = "agent",
      with = {
        agent = "${{ inputs.agent }}",
        prompt = "Feed text (JSON list of lines): ${{ json(items) }}\nSummarize the two feeds above as at most 8 bullets, newest first, one line each with its link.",
      },
    },
    -- The summary arrives on stdin only; run holds no item data.
    append = {
      uses = "sh",
      io = "text",
      with = {
        run = [[
n=${{ json(inputs.notes) }}; case "$n" in "~/"*) n="$HOME/${n#\~/}";; esac
mkdir -p "$n" && { printf '\n## %s\n\n' "$(date +%F)"; cat; } >> "$n/brief.md" && echo "$n/brief.md"
]],
      },
    },
  },
}
