# Bash reads this file once through fd 3. Keep the user's interactive
# configuration and prompt hooks. The socket on fd 4 carries only state.
if [[ -r ~/.bashrc ]]; then source ~/.bashrc; fi

# Signal readiness at the prompt, including after Ctrl+C or a failed command.
# Paths and Readline buffers can contain newlines, so terminate with NUL.
__mc_ready() {
    # Let the manager finish displaying command output before Bash draws
    # PS1. Otherwise a panel command can leave a stray prompt in scrollback.
    local ack
    builtin printf 'P%s\0' "$PWD" >&4
    IFS= read -r -n 1 ack <&4
}
if [[ $(declare -p PROMPT_COMMAND 2>/dev/null) == "declare -a "* ]]; then
    PROMPT_COMMAND+=(__mc_ready)
else
    PROMPT_COMMAND="${PROMPT_COMMAND:+$PROMPT_COMMAND
}__mc_ready"
fi

# Sync through Readline rather than typing an escaped command into the PTY.
# Neither a directory name nor a draft should be executable on Ctrl+O.
__mc_load() {
    local dir point line
    IFS= read -r -t 1 -d '' dir <&4 || return
    IFS= read -r -d '' point <&4 || return
    IFS= read -r -d '' line <&4 || return
    if [[ -n $dir && $dir != "$PWD" ]]; then
        builtin cd -- "$dir" || { builtin printf 'E%s\0' "$PWD" >&4; return; }
    fi
    READLINE_LINE=$line
    READLINE_POINT=$point
    builtin printf 'R%s\0' "$PWD" >&4
}
__mc_save() {
    builtin printf 'L%s:%s\0' "$READLINE_POINT" "$READLINE_LINE" >&4
}
bind -x '"\e[98~":__mc_load'
bind -x '"\e[99~":__mc_save'
