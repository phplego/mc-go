# Keep the user's prompt function. Signal readiness once per command, not
# on every repaint requested by the line editor.
functions -e fish_right_prompt
function __mc_ready --on-event fish_prompt
    builtin printf 'P%s\0' "$PWD" >&4
    read -l -n 1 ack < /dev/fd/3
end

# Read complete NUL-delimited fields, including spaces and newlines.
# The buffer is data: only Enter can submit it as a command.
function __mc_load
    # With -n Fish reads up to the delimiter without consuming the next
    # field in the same pipe read. Use the largest signed count.
    set -l limit 2147483647
    read -lz -n $limit dir < /dev/fd/3; or return
    read -lz -n $limit point < /dev/fd/3; or return
    read -lz -n $limit line < /dev/fd/3; or return
    if test -n "$dir"; and test "$dir" != "$PWD"
        builtin cd -- "$dir"; or begin
            builtin printf 'E%s\0' "$PWD" >&4
            return
        end
    end
    commandline -r -- "$line"
    commandline -C "$point"
    # Only the hidden prompt capture needs a full repaint.
    test -z "$dir"; and commandline -f repaint
    builtin printf 'R%s\0' "$PWD" >&4
end

# commandline prints a final newline; keep embedded line breaks together.
function __mc_save
    builtin printf 'L%s:%s\0' (commandline -C) (commandline | string collect -N) >&4
end
bind \e\[98~ __mc_load
bind \e\[99~ __mc_save
