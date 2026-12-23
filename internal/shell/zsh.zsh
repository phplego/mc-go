# Zsh loads the user's startup files first. Append our hook so precmd can
# change the directory or prompt before the panel reads the new state.
__mc_ready() {
    local ack
    builtin printf 'P%s\0' "$PWD" >&4
    IFS= read -r -k 1 -u 4 ack
}
precmd_functions+=(__mc_ready)

# Assign BUFFER directly. Pasting a draft into the terminal would execute
# embedded newlines and would interpret key sequences as editor commands.
__mc_load() {
    local dir point line
    IFS= read -r -t 1 -d '' dir <&4 || return
    IFS= read -r -d '' point <&4 || return
    IFS= read -r -d '' line <&4 || return
    if [[ -n $dir && $dir != "$PWD" ]]; then
        builtin cd -- "$dir" || { builtin printf 'E%s\0' "$PWD" >&4; return; }
    fi
    BUFFER=$line
    CURSOR=$point
    zle redisplay
    builtin printf 'R%s\0' "$PWD" >&4
}

# ZLE reports character positions, even for a multibyte draft.
__mc_save() {
    builtin printf 'L%s:%s\0' "$CURSOR" "$BUFFER" >&4
}
zle -N __mc_load
zle -N __mc_save
bindkey '^[[98~' __mc_load
bindkey '^[[99~' __mc_save
