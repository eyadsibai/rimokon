# fish completion for rimokon (https://github.com/eyadsibai/rimokon)

function __rimokon_config
    set -l dir $HOME/.config
    if set -q XDG_CONFIG_HOME; and test -n "$XDG_CONFIG_HOME"
        set dir $XDG_CONFIG_HOME
    end
    echo $dir/rimokon/config.toml
end

# The TVs and the speakers set up, as rimokon lists them, from the settings' text: a Tab never runs the config
function __rimokon_tvs
    command rimokon --complete tvs 2>/dev/null </dev/null | string replace -r '^\*' '' | string trim | string split -f1 ' '
end

function __rimokon_speakers
    command rimokon --complete speakers 2>/dev/null </dev/null | string trim | string split -f1 ' '
end

# The Jellyfin and Plex libraries set up.
function __rimokon_libraries
    command rimokon --complete libraries 2>/dev/null </dev/null
end

function __rimokon_scenes
    for f in (path dirname (__rimokon_config))/scenes/*
        test -f $f; and path basename $f
    end
end

# The words from the subcommand on, skipping -t/--tv TV and -s/--speaker SPEAKER
function __rimokon_args
    set -l t (commandline -opc)[2..-1]
    while set -q t[1]
        switch $t[1]
            case -t -s --tv --speaker
                set t $t[3..-1]
            case '-*'
                set t $t[2..-1]
            case '*'
                printf '%s\n' $t
                return 0
        end
    end
    return 1
end

function __rimokon_needs_command
    not __rimokon_args >/dev/null
end

# __rimokon_at CMD [N]: the subcommand is CMD (and N words follow it so far)
function __rimokon_at -a cmd n
    set -l a (__rimokon_args)
    test "$a[1]" = $cmd; or return 1
    test -z "$n"; or test (count $a) -eq (math $n + 1)
end

# The command for the TV `rimokon tv` talks to (by name, prefix or kind; the last -t counts,
# as in rimokon): __rimokon_lg, __rimokon_samsung, __rimokon_cec, __rimokon_androidtv or __rimokon_firetv (an LG, Samsung,
# HDMI-CEC, Android or Fire TV's commands, below), or tv_dlna / tv_chromecast for a TV set up for casting only
function __rimokon_tv_tool
    set -l t (commandline -opc)[2..-1]
    set -l name
    while set -q t[1]
        switch $t[1]
            case -t --tv
                set -q t[2]; and set name $t[2]
                set t $t[3..-1]
            case '--tv=*'
                set name (string replace -- --tv= '' $t[1])
                set t $t[2..-1]
            case -s --speaker
                set t $t[3..-1]
            case '--speaker=*'
                set t $t[2..-1]
            case '-*'
                set t $t[2..-1]
            case '*'
                break
        end
    end
    set -q name[1]; and set name -t $name
    set -l kind (command rimokon $name --complete tvs 2>/dev/null </dev/null | string match -rg '^\* \S+ +(\S+)') # the one marked
    switch "$kind"
        case lg ''
            echo __rimokon_lg
        case samsung
            echo __rimokon_samsung
        case androidtv
            echo __rimokon_androidtv
        case firetv
            echo __rimokon_firetv
        case roku
            echo __rimokon_roku
        case dlna
            echo tv_dlna
        case chromecast
            echo tv_chromecast
        case cec
            echo __rimokon_cec
    end
end

# rimokon tv ... and rimokon screen ...: what the commands below would offer
function __rimokon_delegate -a tool keep
    # keep: pass the subcommand on too (rimokon headless ... is rimokon screen headless ...)
    set -l a (__rimokon_args)
    test -n "$keep"; or set a $a[2..-1]
    test -n "$tool"; or return
    if test $tool = tv_dlna # a casting-only TV: what rimokon tv takes
        if not set -q a[1]
            printf '%s\n' $__rimokon_tv_dlna_cmds
        else if test "$a[1]" = cast
            __fish_complete_path (commandline -ct)
        end
        return
    end
    if test $tool = tv_chromecast # a Google Cast device: what rimokon tv takes
        if not set -q a[1]
            printf '%s\n' $__rimokon_tv_chromecast_cmds
        else if test "$a[1]" = cast
            __fish_complete_path (commandline -ct)
        else if contains -- "$a[1]" vol volume; and not set -q a[2]
            printf '%s\n' up down
        end
        return
    end
    # Joined first, and the token quoted: an empty list would make the whole argument vanish
    set -l line (string join ' ' -- $tool (string escape -- $a))
    complete -C "$line $(commandline -ct)"
end

# >>> commands: written from the help, by core/internal/cli/completions_test.go
complete -c rimokon -n __rimokon_needs_command -a version -d 'Installed Rimokon version'
complete -c rimokon -n __rimokon_needs_command -a demo -d 'Try a simulated TV and speaker'
complete -c rimokon -n __rimokon_needs_command -a setup -d 'Look for TVs and speakers, pair, name and save them'
complete -c rimokon -n __rimokon_needs_command -a tvs -d 'The TVs set up'
complete -c rimokon -n __rimokon_needs_command -a speakers -d 'The speakers set up'
complete -c rimokon -n __rimokon_needs_command -a use -d 'Make this the TV commands go to'
complete -c rimokon -n __rimokon_needs_command -a link -d 'Send the TV\'s volume and mute to this speaker'
complete -c rimokon -n __rimokon_needs_command -a forget -d 'Remove a TV'
complete -c rimokon -n __rimokon_needs_command -a discover -d 'List the TVs and speakers on the network'
complete -c rimokon -n __rimokon_needs_command -a adapters -d 'List the HDMI-CEC adapters on this computer'
complete -c rimokon -n __rimokon_needs_command -a status -d 'TV power, app and volume'
complete -c rimokon -n __rimokon_needs_command -a doctor -d 'Check the setup and say what to fix'
complete -c rimokon -n __rimokon_needs_command -a explain -d 'Show the intended target without running a command'
complete -c rimokon -n __rimokon_needs_command -a logs -d 'What Rimokon did and why it failed'
complete -c rimokon -n __rimokon_needs_command -a on -d 'Turn the TV on'
complete -c rimokon -n __rimokon_needs_command -a off -d 'Turn the TV off'
complete -c rimokon -n __rimokon_needs_command -a tv -d 'Control the TV'
complete -c rimokon -n __rimokon_needs_command -a schedule -d 'Recurring actions (Linux)'
complete -c rimokon -n __rimokon_needs_command -a youtube -d 'Play a YouTube video, or search YouTube'
complete -c rimokon -n __rimokon_needs_command -a apps -d 'Your favourite apps and which this TV can open'
complete -c rimokon -n __rimokon_needs_command -a show -d 'Ask this TV to open a saved show'
complete -c rimokon -n __rimokon_needs_command -a shows -d 'Save, list or remove the shows on the remote'
complete -c rimokon -n __rimokon_needs_command -a app -d 'Open an app (no name: list them)'
complete -c rimokon -n __rimokon_needs_command -a close -d 'Close an app, back to what was on'
complete -c rimokon -n __rimokon_needs_command -a input -d 'List the TV\'s inputs, or switch to one'
complete -c rimokon -n __rimokon_needs_command -a key -d 'Press remote keys'
complete -c rimokon -n __rimokon_needs_command -a notify -d 'A message on the TV'
complete -c rimokon -n __rimokon_needs_command -a alert -d 'A message with an OK button'
complete -c rimokon -n __rimokon_needs_command -a open -d 'Open a link in the TV\'s browser'
complete -c rimokon -n __rimokon_needs_command -a type -d 'Type into the TV\'s keyboard'
complete -c rimokon -n __rimokon_needs_command -a gridtype -d 'Type on an app\'s letter grid (Plex, Prime Video, Shahid)'
complete -c rimokon -n __rimokon_needs_command -a voice -d 'Talk to the TV'
complete -c rimokon -n __rimokon_needs_command -a play -d 'Play'
complete -c rimokon -n __rimokon_needs_command -a pause -d 'Pause'
complete -c rimokon -n __rimokon_needs_command -a stop -d 'Stop'
complete -c rimokon -n __rimokon_needs_command -a ff -d 'Fast forward'
complete -c rimokon -n __rimokon_needs_command -a rew -d 'Rewind'
complete -c rimokon -n __rimokon_needs_command -a shot -d 'A screenshot of the TV'
complete -c rimokon -n __rimokon_needs_command -a peek -d 'Watch the TV\'s screen in a window'
complete -c rimokon -n __rimokon_needs_command -a present -d 'Show photos, a PDF or slides on TVs'
complete -c rimokon -n __rimokon_needs_command -a test-screen -d 'Show patterns for a visual screen check'
complete -c rimokon -n __rimokon_needs_command -a pair -d 'Pair with the TV again'
complete -c rimokon -n __rimokon_needs_command -a sonos -d 'Control the Sonos speaker'
complete -c rimokon -n __rimokon_needs_command -a sound-mode -d 'List or set a sound mode'
complete -c rimokon -n __rimokon_needs_command -a picture-mode -d 'Ask for a TV picture mode'
complete -c rimokon -n __rimokon_needs_command -a speaker -d 'A speaker\'s group, and a Denon/Marantz receiver\'s power and input'
complete -c rimokon -n __rimokon_needs_command -a vol -d 'Volume: the TV, or its speaker'
complete -c rimokon -n __rimokon_needs_command -a mute -d 'Mute'
complete -c rimokon -n __rimokon_needs_command -a unmute -d 'Unmute'
complete -c rimokon -n __rimokon_needs_command -a remote -d 'A remote in this terminal'
complete -c rimokon -n __rimokon_needs_command -a pipe -d 'A live connection for the bar'
complete -c rimokon -n __rimokon_needs_command -a message -d 'Show a full-screen message or save a preview'
complete -c rimokon -n __rimokon_needs_command -a cast -d 'Play videos on the TV'
complete -c rimokon -n __rimokon_needs_command -a move -d 'Go on watching on another TV'
complete -c rimokon -n __rimokon_needs_command -a seek -d 'Jump to a point in what\'s cast'
complete -c rimokon -n __rimokon_needs_command -a videos -d 'Recent videos, as JSON'
complete -c rimokon -n __rimokon_needs_command -a gui -d 'Open the caster window'
complete -c rimokon -n __rimokon_needs_command -a library -d 'A Jellyfin or Plex library to cast from'
complete -c rimokon -n __rimokon_needs_command -a plex -d 'Your Plex account, and its servers to cast from'
complete -c rimokon -n __rimokon_needs_command -a screen -d 'The TV as a wireless screen'
complete -c rimokon -n __rimokon_needs_command -a headless -d 'Just the virtual TV monitor'
complete -c rimokon -n __rimokon_needs_command -a devmode -d 'LG Developer Mode'
complete -c rimokon -n __rimokon_needs_command -a wait-tv -d 'Wait until the TV answers'
complete -c rimokon -n __rimokon_needs_command -a firewall -d 'Let the TV reach this machine'
complete -c rimokon -n __rimokon_needs_command -a activity -d 'Start a scene and put settings back later'
complete -c rimokon -n __rimokon_needs_command -a scenes -d 'List scenes'
complete -c rimokon -n __rimokon_needs_command -a mqtt -d 'Share the TVs with Home Assistant'
complete -c rimokon -n __rimokon_needs_command -a mpris -d 'The TV as a media player for media keys'
complete -c rimokon -n __rimokon_needs_command -a palette -d 'Search saved rooms, apps, shows and scenes on Linux'
complete -c rimokon -n __rimokon_needs_command -a menu -d 'The TV submenu in the Omarchy menu'
complete -c rimokon -n __rimokon_needs_command -a omarchy -d 'Rimokon on an Omarchy desktop: the bar, the menu, windows and keys'
complete -c rimokon -n __rimokon_needs_command -a web -d 'A remote for phones on your network'
complete -c rimokon -n __rimokon_needs_command -a agents -d 'Install the Rimokon skill for AI agents'
complete -c rimokon -n __rimokon_needs_command -a mcp -d 'An MCP server, for AI apps to control the TV'
complete -c rimokon -n __rimokon_needs_command -a help -d 'Command help and settings'
complete -c rimokon -n __rimokon_needs_command -a volume -d 'Alias for vol'
complete -c rimokon -n __rimokon_needs_command -a log -d 'Write a log line'
complete -c rimokon -n __rimokon_needs_command -a settings -d 'Bring what an older version left'
complete -c rimokon -n '__rimokon_at library 0' -a add -d 'Set up a Jellyfin or Plex server'
complete -c rimokon -n '__rimokon_at library 0' -a discover -d 'Look for DLNA media servers'
complete -c rimokon -n '__rimokon_at library 0' -a browse -d 'Browse a DLNA folder'
complete -c rimokon -n '__rimokon_at library 0' -a list -d 'The libraries set up'
complete -c rimokon -n '__rimokon_at library 0' -a remove -d 'Forget a library'
complete -c rimokon -n '__rimokon_at library 0' -a search -d 'Find movies and episodes'
complete -c rimokon -n '__rimokon_at library 0' -a recent -d 'What was added last'
complete -c rimokon -n '__rimokon_at library 0' -a continue -d 'What you were watching'
complete -c rimokon -n '__rimokon_at plex 0' -a login -d 'Sign in to Plex with a code'
complete -c rimokon -n '__rimokon_at plex 0' -a servers -d 'The Plex servers your account reaches'
complete -c rimokon -n '__rimokon_at plex 0' -a use -d 'Cast from one of your Plex servers'
complete -c rimokon -n '__rimokon_at plex 0' -a continue -d 'What you were watching on Plex'
complete -c rimokon -n '__rimokon_at plex 0' -a resume -d 'Go on with it on a TV'
complete -c rimokon -n '__rimokon_at plex 0' -a bind -d 'Tie the Plex app on a TV to it'
complete -c rimokon -n '__rimokon_at plex 0' -a unbind -d 'Leave the Plex app on a TV alone'
complete -c rimokon -n '__rimokon_at plex 0' -a titles -d 'Show what Plex plays on a TV'
complete -c rimokon -n '__rimokon_at plex 0' -a logout -d 'Sign out of Plex'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a on -d 'Wake the TV and stream to it'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a extend -d 'The TV as an extra 4K monitor'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a mirror -d 'The TV shows this screen'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a off -d 'Stop and put the TV back'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a toggle -d 'Off when active, on otherwise'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a audio -d 'Audio on the TV or this machine'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a headless -d 'Just the virtual TV monitor'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a status -d 'Off, extend or mirror'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a setup -d 'The one-time setup, guided'
complete -c __rimokon_screen -n 'test -z "$(__rimokon_screen_sub)"' -a pair -d 'Pair Moonlight: type the TV\'s PIN here'
complete -c __rimokon_lg -n __fish_use_subcommand -a status -d 'Power state, app on screen, volume'
complete -c __rimokon_lg -n __fish_use_subcommand -a on -d 'Turn the TV on (Wake-on-LAN)'
complete -c __rimokon_lg -n __fish_use_subcommand -a off -d 'Turn the TV off'
complete -c __rimokon_lg -n __fish_use_subcommand -a screen -d 'Blank the panel, keep the sound (off|on)'
complete -c __rimokon_lg -n __fish_use_subcommand -a vol -d 'Show or set the volume'
complete -c __rimokon_lg -n __fish_use_subcommand -a mute -d 'Mute'
complete -c __rimokon_lg -n __fish_use_subcommand -a unmute -d 'Unmute'
complete -c __rimokon_lg -n __fish_use_subcommand -a play -d 'Play'
complete -c __rimokon_lg -n __fish_use_subcommand -a pause -d 'Pause'
complete -c __rimokon_lg -n __fish_use_subcommand -a stop -d 'Stop'
complete -c __rimokon_lg -n __fish_use_subcommand -a ff -d 'Fast forward'
complete -c __rimokon_lg -n __fish_use_subcommand -a rew -d 'Rewind'
complete -c __rimokon_lg -n __fish_use_subcommand -a input -d 'List inputs, or switch to one'
complete -c __rimokon_lg -n __fish_use_subcommand -a apps -d 'List installed apps'
complete -c __rimokon_lg -n __fish_use_subcommand -a app -d 'Launch an app'
complete -c __rimokon_lg -n __fish_use_subcommand -a close -d 'Close an app'
complete -c __rimokon_lg -n __fish_use_subcommand -a foreground -d 'The app on screen'
complete -c __rimokon_lg -n __fish_use_subcommand -a open -d 'Open a URL in the TV browser'
complete -c __rimokon_lg -n __fish_use_subcommand -a youtube -d 'Play a YouTube video'
complete -c __rimokon_lg -n __fish_use_subcommand -a ytsearch -d 'Search YouTube'
complete -c __rimokon_lg -n __fish_use_subcommand -a notify -d 'Show a toast on the TV'
complete -c __rimokon_lg -n __fish_use_subcommand -a alert -d 'Show a message with an OK button'
complete -c __rimokon_lg -n __fish_use_subcommand -a shot -d 'Save a screenshot of the TV'
complete -c __rimokon_lg -n __fish_use_subcommand -a peek -d 'Watch the TV\'s screen in a window'
complete -c __rimokon_lg -n __fish_use_subcommand -a key -d 'Press remote keys'
complete -c __rimokon_lg -n __fish_use_subcommand -a type -d 'Type into the TV\'s keyboard'
complete -c __rimokon_lg -n __fish_use_subcommand -a gridtype -d 'Type on Plex, Prime Video or Shahid\'s letter grid'
complete -c __rimokon_lg -n __fish_use_subcommand -a remote -d 'Interactive remote in this terminal'
complete -c __rimokon_lg -n __fish_use_subcommand -a pipe -d 'Drive one connection from stdin'
complete -c __rimokon_lg -n __fish_use_subcommand -a cast -d 'Play videos on the TV'
complete -c __rimokon_lg -n __fish_use_subcommand -a devmode -d 'Keep LG Developer Mode alive'
complete -c __rimokon_lg -n __fish_use_subcommand -a pair -d 'Pair again'
complete -c __rimokon_lg -n __fish_use_subcommand -a host -d 'The TV\'s address'
complete -c __rimokon_samsung -n __fish_use_subcommand -a status -d 'Model, power state, volume'
complete -c __rimokon_samsung -n __fish_use_subcommand -a on -d 'Turn the TV on (Wake-on-LAN)'
complete -c __rimokon_samsung -n __fish_use_subcommand -a off -d 'Turn the TV off'
complete -c __rimokon_samsung -n __fish_use_subcommand -a vol -d 'Show or set the volume'
complete -c __rimokon_samsung -n __fish_use_subcommand -a mute -d 'Mute'
complete -c __rimokon_samsung -n __fish_use_subcommand -a unmute -d 'Unmute'
complete -c __rimokon_samsung -n __fish_use_subcommand -a play -d 'Play'
complete -c __rimokon_samsung -n __fish_use_subcommand -a pause -d 'Pause'
complete -c __rimokon_samsung -n __fish_use_subcommand -a stop -d 'Stop'
complete -c __rimokon_samsung -n __fish_use_subcommand -a ff -d 'Fast forward'
complete -c __rimokon_samsung -n __fish_use_subcommand -a rew -d 'Rewind'
complete -c __rimokon_samsung -n __fish_use_subcommand -a input -d 'Source menu, or HDMI N'
complete -c __rimokon_samsung -n __fish_use_subcommand -a apps -d 'List apps'
complete -c __rimokon_samsung -n __fish_use_subcommand -a app -d 'Launch an app'
complete -c __rimokon_samsung -n __fish_use_subcommand -a open -d 'Open a URL in the TV browser'
complete -c __rimokon_samsung -n __fish_use_subcommand -a youtube -d 'Play a YouTube video'
complete -c __rimokon_samsung -n __fish_use_subcommand -a key -d 'Press remote keys'
complete -c __rimokon_samsung -n __fish_use_subcommand -a remote -d 'Interactive remote in this terminal'
complete -c __rimokon_samsung -n __fish_use_subcommand -a pipe -d 'Drive one connection from stdin'
complete -c __rimokon_samsung -n __fish_use_subcommand -a cast -d 'Play videos on the TV'
complete -c __rimokon_samsung -n __fish_use_subcommand -a pair -d 'Pair with a TV'
complete -c __rimokon_samsung -n __fish_use_subcommand -a host -d 'The TV\'s address'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a pair -d 'Pair; type the code the TV shows'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a status -d 'Power state, app on screen, volume'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a on -d 'Turn the TV on'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a off -d 'Standby'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a vol -d 'Show or set the volume'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a mute -d 'Mute'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a unmute -d 'Unmute'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a play -d 'Play'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a pause -d 'Pause'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a stop -d 'Stop'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a ff -d 'Fast forward'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a rew -d 'Rewind'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a next -d 'Next'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a prev -d 'Previous'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a input -d 'Input menu, or HDMI N'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a apps -d 'Apps known by name'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a app -d 'Launch an app or open a link'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a foreground -d 'The app on screen'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a open -d 'Open a link on the TV'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a youtube -d 'Play a YouTube video'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a ytsearch -d 'Search YouTube'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a key -d 'Press remote keys'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a type -d 'Type into the text field on screen'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a voice -d 'Talk to the TV'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a remote -d 'Interactive remote in this terminal'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a pipe -d 'Drive one connection from stdin'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a cast -d 'Play videos on the TV'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a host -d 'The TV\'s address'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a adb -d 'Network debugging (ADB): set up, check, stop'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a shot -d 'Save a screenshot of the TV (ADB)'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a peek -d 'Watch the TV\'s screen in a window (ADB)'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a playing -d 'What\'s playing and where (ADB)'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a seek -d 'Jump in what\'s playing (ADB)'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a close -d 'Stop an app (ADB)'
complete -c __rimokon_androidtv -n __fish_use_subcommand -a moonlight -d 'Open Moonlight (rimokon screen uses it)'
complete -c __rimokon_firetv -n __fish_use_subcommand -a pair -d 'Allow this computer on the TV'
complete -c __rimokon_firetv -n __fish_use_subcommand -a status -d 'Power, app on screen, what\'s playing'
complete -c __rimokon_firetv -n __fish_use_subcommand -a host -d 'The TV\'s address'
complete -c __rimokon_firetv -n __fish_use_subcommand -a on -d 'Turn the TV on'
complete -c __rimokon_firetv -n __fish_use_subcommand -a off -d 'Standby'
complete -c __rimokon_firetv -n __fish_use_subcommand -a vol -d 'Step, show or set the volume'
complete -c __rimokon_firetv -n __fish_use_subcommand -a mute -d 'Mute'
complete -c __rimokon_firetv -n __fish_use_subcommand -a unmute -d 'Unmute'
complete -c __rimokon_firetv -n __fish_use_subcommand -a play -d 'Play'
complete -c __rimokon_firetv -n __fish_use_subcommand -a pause -d 'Pause'
complete -c __rimokon_firetv -n __fish_use_subcommand -a stop -d 'Stop'
complete -c __rimokon_firetv -n __fish_use_subcommand -a ff -d 'Fast forward'
complete -c __rimokon_firetv -n __fish_use_subcommand -a rew -d 'Rewind'
complete -c __rimokon_firetv -n __fish_use_subcommand -a next -d 'Next'
complete -c __rimokon_firetv -n __fish_use_subcommand -a prev -d 'Previous'
complete -c __rimokon_firetv -n __fish_use_subcommand -a playing -d 'What\'s playing and where'
complete -c __rimokon_firetv -n __fish_use_subcommand -a seek -d 'Jump in what\'s playing'
complete -c __rimokon_firetv -n __fish_use_subcommand -a apps -d 'The apps installed'
complete -c __rimokon_firetv -n __fish_use_subcommand -a app -d 'Launch an app'
complete -c __rimokon_firetv -n __fish_use_subcommand -a close -d 'Stop an app'
complete -c __rimokon_firetv -n __fish_use_subcommand -a foreground -d 'The app on screen'
complete -c __rimokon_firetv -n __fish_use_subcommand -a youtube -d 'Play a YouTube video'
complete -c __rimokon_firetv -n __fish_use_subcommand -a ytsearch -d 'Search YouTube'
complete -c __rimokon_firetv -n __fish_use_subcommand -a key -d 'Press remote keys'
complete -c __rimokon_firetv -n __fish_use_subcommand -a type -d 'Type into the text field on screen'
complete -c __rimokon_firetv -n __fish_use_subcommand -a shot -d 'Save a screenshot of the TV'
complete -c __rimokon_firetv -n __fish_use_subcommand -a peek -d 'Watch the TV\'s screen in a window'
complete -c __rimokon_firetv -n __fish_use_subcommand -a remote -d 'Interactive remote in this terminal'
complete -c __rimokon_firetv -n __fish_use_subcommand -a pipe -d 'Drive one connection from stdin'
complete -c __rimokon_cec -n __fish_use_subcommand -a status -d 'Power state and volume'
complete -c __rimokon_cec -n __fish_use_subcommand -a on -d 'Turn the TV on'
complete -c __rimokon_cec -n __fish_use_subcommand -a off -d 'Standby'
complete -c __rimokon_cec -n __fish_use_subcommand -a input -d 'Switch the TV to this computer'
complete -c __rimokon_cec -n __fish_use_subcommand -a vol -d 'Show or set the volume'
complete -c __rimokon_cec -n __fish_use_subcommand -a mute -d 'Mute'
complete -c __rimokon_cec -n __fish_use_subcommand -a unmute -d 'Unmute'
complete -c __rimokon_cec -n __fish_use_subcommand -a play -d 'Play'
complete -c __rimokon_cec -n __fish_use_subcommand -a pause -d 'Pause'
complete -c __rimokon_cec -n __fish_use_subcommand -a stop -d 'Stop'
complete -c __rimokon_cec -n __fish_use_subcommand -a ff -d 'Fast forward'
complete -c __rimokon_cec -n __fish_use_subcommand -a rew -d 'Rewind'
complete -c __rimokon_cec -n __fish_use_subcommand -a next -d 'Next'
complete -c __rimokon_cec -n __fish_use_subcommand -a prev -d 'Previous'
complete -c __rimokon_cec -n __fish_use_subcommand -a key -d 'Press remote keys'
complete -c __rimokon_cec -n __fish_use_subcommand -a remote -d 'Interactive remote in this terminal'
complete -c __rimokon_cec -n __fish_use_subcommand -a pipe -d 'Drive one connection from stdin'
complete -c __rimokon_cec -n __fish_use_subcommand -a find -d 'List the CEC adapters on this computer'
complete -c __rimokon_cec -n __fish_use_subcommand -a host -d 'The TV\'s adapter'
complete -c __rimokon_roku -n __fish_use_subcommand -a 'find status host on off vol mute unmute play pause ff rew input apps app youtube key type remote pipe'
set -g __rimokon_cast_cmds play add pause resume toggle seek sub-offset recent history next prev jump restart remove move clear stop vol speakers resync status quit
set -g __rimokon_tv_dlna_cmds status host vol volume mute unmute cast
set -g __rimokon_tv_chromecast_cmds status host on vol volume mute unmute play pause stop youtube cast
# <<< commands

# An LG TV's commands (rimokon tv <command>) are completed as if it were a program of its own.
complete -c __rimokon_lg -f
complete -c __rimokon_lg -n '__fish_seen_subcommand_from notify' -l stdin -d 'Read the message on stdin'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from alert' -l stdin -d 'Read the message on stdin'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from alert' -l for -r -d 'Close after a duration'

complete -c __rimokon_lg -n '__fish_seen_subcommand_from key' -a 'UP DOWN LEFT RIGHT ENTER BACK HOME EXIT MENU INFO VOLUMEUP VOLUMEDOWN MUTE CHANNELUP CHANNELDOWN RED GREEN YELLOW BLUE'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from cast' -F
complete -c __rimokon_lg -n '__fish_seen_subcommand_from screen' -a 'off on'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from type' -l enter -d 'Press Enter after typing'
complete -c __rimokon_lg -n 'test (count (commandline -opc)) -eq 2; and __fish_seen_subcommand_from gridtype' -l replace -d 'Clear the search box first'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from devmode; and not __fish_seen_subcommand_from install' -a 'renew status fetch set gui install'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from devmode; and __fish_seen_subcommand_from install' -a moonlight
complete -c __rimokon_lg -n '__fish_seen_subcommand_from shot' -F
complete -c __rimokon_lg -n '__fish_seen_subcommand_from open youtube ytsearch' -l stdin -d 'Read it from stdin'
complete -c __rimokon_lg -n '__fish_seen_subcommand_from ytsearch' -l on-tv -d 'Show the results on the TV'

# A Samsung TV's, the same way
complete -c __rimokon_samsung -f

complete -c __rimokon_samsung -n '__fish_seen_subcommand_from key' -a 'UP DOWN LEFT RIGHT ENTER RETURN HOME EXIT MENU INFO SOURCE VOLUP VOLDOWN MUTE CHUP CHDOWN PLAY PAUSE STOP FF REWIND POWER RED GREEN YELLOW CYAN'
complete -c __rimokon_samsung -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_samsung -n '__fish_seen_subcommand_from cast' -F
complete -c __rimokon_samsung -n '__fish_seen_subcommand_from open youtube' -l stdin -d 'Read it from stdin'

# The same for a TV over HDMI-CEC
complete -c __rimokon_cec -f

complete -c __rimokon_cec -n '__fish_seen_subcommand_from key' -a 'UP DOWN LEFT RIGHT ENTER BACK HOME MENU INFO INPUT POWER VOLUMEUP VOLUMEDOWN MUTE PLAY PAUSE PLAYPAUSE STOP FF REW NEXT PREV CHANNELUP CHANNELDOWN GUIDE RED GREEN YELLOW BLUE'
complete -c __rimokon_cec -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_cec -n '__fish_seen_subcommand_from find' -l json -d 'As JSON'

# Roku ECP, selected through rimokon tv.
complete -c __rimokon_roku -f
complete -c __rimokon_roku -n '__fish_seen_subcommand_from key' -a 'UP DOWN LEFT RIGHT OK ENTER SELECT BACK HOME INFO SEARCH BACKSPACE InstantReplay VOLUMEUP VOLUMEDOWN MUTE PLAY FF REW POWERON POWEROFF CHANNELUP CHANNELDOWN InputTuner InputAV1 InputHDMI1 InputHDMI2 InputHDMI3 InputHDMI4'
complete -c __rimokon_roku -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_roku -n '__fish_seen_subcommand_from input' -a '1 2 3 4 tuner av'
complete -c __rimokon_roku -n '__fish_seen_subcommand_from find apps' -l json -d 'JSON output'
complete -c __rimokon_roku -n '__fish_seen_subcommand_from type' -l enter -d 'Press Enter after typing'
complete -c __rimokon_roku -n '__fish_seen_subcommand_from type youtube' -l stdin -d 'Read it from stdin'

# An Android TV's, the same way
complete -c __rimokon_androidtv -f

complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from key' -a 'UP DOWN LEFT RIGHT ENTER BACK HOME MENU INFO SEARCH SETTINGS GUIDE INPUT POWER VOLUMEUP VOLUMEDOWN MUTE PLAY PAUSE PLAYPAUSE STOP FF REW NEXT PREV CHANNELUP CHANNELDOWN RED GREEN YELLOW BLUE'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from cast' -F
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from type' -l enter -d 'Press Enter after typing'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from open youtube ytsearch' -l stdin -d 'Read it from stdin'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from type' -l adb -d 'Type as key presses over ADB'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from adb' -a 'status setup pair connect off'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from apps playing' -l json -d 'As JSON'
complete -c __rimokon_androidtv -n '__fish_seen_subcommand_from shot' -F

# An Amazon Fire TV's
complete -c __rimokon_firetv -f

complete -c __rimokon_firetv -n '__fish_seen_subcommand_from key' -a 'UP DOWN LEFT RIGHT ENTER BACK HOME MENU INFO SEARCH SETTINGS GUIDE POWER VOLUMEUP VOLUMEDOWN MUTE PLAY PAUSE PLAYPAUSE STOP FF REW NEXT PREV CHANNELUP CHANNELDOWN RED GREEN YELLOW BLUE'
complete -c __rimokon_firetv -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_firetv -n '__fish_seen_subcommand_from type' -l enter -d 'Press Enter after typing'
complete -c __rimokon_firetv -n '__fish_seen_subcommand_from type youtube ytsearch' -l stdin -d 'Read it from stdin'
complete -c __rimokon_firetv -n '__fish_seen_subcommand_from apps playing' -l json -d 'As JSON'
complete -c __rimokon_firetv -n '__fish_seen_subcommand_from shot' -F

# __rimokon_sleep_args: at rimokon tv off, or its --in, on a TV rimokon can turn off
function __rimokon_sleep_args
    set -l a (__rimokon_args)
    test "$a[1]" = tv; and test "$a[2]" = off; and test (count $a) -le 3; or return 1
    not contains -- (__rimokon_tv_tool) tv_dlna tv_chromecast
end

# rimokon cast <one of those> ...: the command wins even over a file of that name (./name plays it)
function __rimokon_cast_sub
    set -l a (__rimokon_args)
    test "$a[1]" = cast; and set -q a[2]; and contains -- $a[2] $__rimokon_cast_cmds
end

complete -c rimokon -f
complete -c rimokon -n __rimokon_needs_command -s t -l tv -x -a '(__rimokon_tvs)' -d 'The TV for this command'
complete -c rimokon -n __rimokon_needs_command -s s -l speaker -x -a '(__rimokon_speakers)' -d 'The speaker for this command'

complete -c rimokon -n '__rimokon_at help 0' -a '(command rimokon --complete help 2>/dev/null </dev/null)'
complete -c rimokon -n __rimokon_needs_command -l version -d 'Installed Rimokon version'
complete -c rimokon -n '__rimokon_at logs' -a '-f -n --component --level --bundle --keep-ips --debug-on --debug-off --path'
complete -c rimokon -n '__rimokon_at explain 0' -l json -d 'Print the plan as JSON'
complete -c rimokon -n '__rimokon_at sound-mode 0' -a '--list --json'
complete -c rimokon -n '__rimokon_at picture-mode 0' -a '--list --json'
complete -c rimokon -n '__rimokon_at speaker 0' -a 'power input group join leave'
complete -c rimokon -n '__rimokon_at speaker 1; and contains join (__rimokon_args)' -a '(__rimokon_speakers)'
complete -c rimokon -n '__rimokon_at move' -l off -d 'Turn the first TV off then'
complete -c rimokon -n '__rimokon_at demo' -l help
complete -c rimokon -n '__rimokon_at test-screen' -l panel-care -d 'Open LG TV settings'
complete -c rimokon -n '__rimokon_at present 0' -x -a 'next prev stop status (__rimokon_tvs)'
complete -c rimokon -n '__rimokon_at present 1' -F
complete -c rimokon -n '__rimokon_at message' -l for -x -d 'Duration from 5s to 10m'
complete -c rimokon -n '__rimokon_at message' -l clear -d 'End this message early'
complete -c rimokon -n '__rimokon_at message' -l over -d 'Pause and resume a single film'
complete -c rimokon -n '__rimokon_at message' -l save -r -F -d 'Save the PNG'
complete -c rimokon -n '__rimokon_at message' -l size -r -a 'small medium large'
complete -c rimokon -n '__rimokon_at message' -l font -r -F -a rounded
complete -c rimokon -n '__rimokon_at message' -l color -r -d 'Text colour (#RRGGBB)'
complete -c rimokon -n '__rimokon_at message' -l background -r -d 'Background colour (#RRGGBB)'
complete -c rimokon -n '__rimokon_at message' -l stdin -d 'Read message text from stdin'
complete -c rimokon -n '__rimokon_at activity 0' -a 'status stop forget (__rimokon_scenes)'
complete -c rimokon -n '__rimokon_at activity 1' -l plan -d 'Review without sending'
complete -c rimokon -n '__rimokon_at activity 1' -l keep -d 'Keep the room as it is'
complete -c rimokon -n '__rimokon_at mqtt 0' -a 'review install remove withdraw'
complete -c rimokon -n '__rimokon_at shows 0' -a 'add remove'
complete -c rimokon -n '__rimokon_at shows; and test (__rimokon_args)[2] = add; and test (count (__rimokon_args)) -ge 3' -l kind -x -a 'movie series episode' -d 'Title kind on Netflix, or movie on Disney+'

complete -c rimokon -n '__rimokon_at agents 0' -a 'install status remove'
complete -c rimokon -n '__rimokon_at agents; and contains -- (__rimokon_args)[2] install remove' -a 'claude codex gemini opencode shared claude-desktop cursor vscode'
complete -c rimokon -n __rimokon_needs_command -a '(__rimokon_scenes)' -d Scene

complete -c rimokon -n '__rimokon_at schedule 0' -a 'add list disable remove'
complete -c rimokon -n '__rimokon_at schedule 1; and contains add (commandline -opc)' -a 'daily weekdays weekends'
complete -c rimokon -n '__rimokon_at schedule; and contains list (commandline -opc)' -l json -d 'As JSON'
complete -c rimokon -n '__rimokon_at use 0; or __rimokon_at forget 0' -a '(__rimokon_tvs)'
complete -c rimokon -n '__rimokon_at link 0' -a '(__rimokon_speakers) none'
complete -c rimokon -n '__rimokon_at discover; or __rimokon_at adapters; or __rimokon_at doctor; or __rimokon_at status' -l json -d 'As JSON'
complete -c rimokon -n '__rimokon_at status' -l all -d 'Every configured TV and speaker'
complete -c rimokon -n '__rimokon_at apps' -l json -d 'As JSON'
complete -c rimokon -n '__rimokon_at apps' -l refresh -d 'Ask the TV again'
complete -c rimokon -n '__rimokon_at apps' -l all -d 'Every app installed on the TV'
complete -c rimokon -n '__rimokon_at vol 0' -a 'up down'
complete -c rimokon -n '__rimokon_at headless' -a '(__rimokon_delegate __rimokon_screen keep)'
# rimokon app, close, input, key, notify, alert, open, type, gridtype: as rimokon tv <command>
complete -c rimokon -n '__rimokon_at app; or __rimokon_at close; or __rimokon_at input; or __rimokon_at key; or __rimokon_at notify; or __rimokon_at alert; or __rimokon_at open; or __rimokon_at type; or __rimokon_at gridtype' -a '(__rimokon_delegate (__rimokon_tv_tool) keep)'
complete -c rimokon -n '__rimokon_at shot 0' -F -a '-' -d 'A PNG to stdout'
complete -c rimokon -n '__rimokon_at devmode 0' -a 'renew status fetch set gui install'
complete -c rimokon -n '__rimokon_at devmode 1; and __fish_seen_subcommand_from install' -a moonlight
complete -c rimokon -n '__rimokon_at setup' -l yes -d 'Accept the LG renewal timer offer'
complete -c rimokon -n '__rimokon_at firewall; and string match -q -- "--*" (__rimokon_args)[2]; or __rimokon_at firewall 0' -a remove
complete -c rimokon -n '__rimokon_at firewall' -l speakers -x -a '(__rimokon_speakers)' -d 'For these speakers, in place of the TV'
complete -c rimokon -n '__rimokon_at firewall' -l all-speakers -d 'For every speaker that a cast can play on'
complete -c rimokon -n '__rimokon_at menu 0' -a 'install remove'
complete -c rimokon -n '__rimokon_at omarchy 0' -a 'install status remove'
complete -c rimokon -n '__rimokon_at omarchy; and contains -- (__rimokon_args)[2] status install remove' -a 'widget menu windows keys'
complete -c rimokon -n '__rimokon_at omarchy; and contains -- (__rimokon_args)[2] install remove' -l yes -d 'Without asking'
complete -c rimokon -n '__rimokon_at omarchy; and contains -- (__rimokon_args)[2] install' -l print -d 'Only show what would change'
complete -c rimokon -n '__rimokon_at web' -l port -x -d 'Port to listen on'
complete -c rimokon -n '__rimokon_at web' -l host -x -d 'Address to listen on'
complete -c rimokon -n '__rimokon_at web' -l new-token -d 'A new link; phones open it again'
complete -c rimokon -n '__rimokon_at web' -l simple -d 'The link opens a few large buttons'
complete -c rimokon -n '__rimokon_at web' -l guest -d "A link for a guest: one TV, for a time"
complete -c rimokon -n '__rimokon_at web' -l tv -x -a '(__rimokon_tvs)' -d "The guest's TV"
complete -c rimokon -n '__rimokon_at web' -l expires -x -d "When the guest's link ends: 3h, 90m"
complete -c rimokon -n '__rimokon_at web' -l max-vol -x -d "How loud a guest may go, 0 to 100"
complete -c rimokon -n '__rimokon_at web' -l guest-list -d "The guest links there are"
complete -c rimokon -n '__rimokon_at web' -l guest-revoke -x -d "End a guest link, by its ID"
complete -c rimokon -n '__rimokon_at mcp' -l help -d 'What it does and how to add it'
complete -c rimokon -n '__rimokon_at youtube 0' -a search -d 'Search YouTube (--on-tv: on the TV)'
complete -c rimokon -n '__rimokon_at youtube 0' -l stdin -d 'The link from stdin'
complete -c rimokon -n '__rimokon_at youtube; and contains -- (__rimokon_args)[2] search' -l on-tv -d 'Show the results on the TV (LG)'
complete -c rimokon -n '__rimokon_at youtube; and contains -- (__rimokon_args)[2] search' -l stdin -d 'The search from stdin'
complete -c rimokon -n '__rimokon_at cast 0' -a "$__rimokon_cast_cmds" -d 'Queue command'
complete -c rimokon -n '__rimokon_at remote 0; or __rimokon_at cast 0' -l window -d 'In a window of its own (Linux, with Quickshell or Qt 6)'
complete -c rimokon -n '__rimokon_at remote 1; or __rimokon_at cast 1; and contains -- (__rimokon_args)[2] --window' -l toggle -d 'Close it when it is open'
complete -c rimokon -n '__rimokon_at remote 1; or __rimokon_at cast 1; and contains -- (__rimokon_args)[2] --window' -l check -d 'Say whether it can open here'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -F
complete -c rimokon -n '__rimokon_at cast 0' -l plan -d 'Preview media and targets offline'
complete -c rimokon -n '__rimokon_at cast; and contains -- --plan (__rimokon_args); and not contains -- --window (__rimokon_args)' -l json -d 'Print the plan as JSON'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l transcode -d 'Always convert with ffmpeg'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l no-subs -d 'No subtitles'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l audio -d 'Only the sound; desktop is what this computer plays'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l bluetooth -d 'With --audio desktop: over Bluetooth instead'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l from-start -d 'Whatever place is remembered'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l at -x -d 'Start there: 1:02:03'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l folder -d 'Then the rest of its folder'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l stdin -d 'Files and links from stdin, one a line'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l library -d 'Items from a Jellyfin or Plex library'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l to -x -a '(__rimokon_tvs)' -d 'On these TVs at once (commas between)'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args)' -l all -d 'On every TV at once'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args); and not contains -- --plan (__rimokon_args)' -l speakers -x -a '(__rimokon_speakers)' -d 'The sound, on these Sonos speakers at once (commas between)'
complete -c rimokon -n '__rimokon_at cast; and not __rimokon_cast_sub; and not contains -- --window (__rimokon_args); and not contains -- --plan (__rimokon_args)' -l all-speakers -d 'The sound, on every Sonos speaker at once'
complete -c rimokon -n '__rimokon_at settings 0' -a move -d 'Give the folders their new name'
complete -c rimokon -n '__rimokon_at library 1; and contains -- (__rimokon_args)[2] discover' -a dlna
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] browse' -l container -x
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] browse' -l offset -x
complete -c rimokon -n '__rimokon_at library 1; and contains -- (__rimokon_args)[2] add' -a 'jellyfin plex dlna'
complete -c rimokon -n '__rimokon_at library 1; and contains -- (__rimokon_args)[2] remove' -a '(__rimokon_libraries)'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] add' -l name -x -d 'Name it'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] add; and contains -- jellyfin (__rimokon_args)[3]' -l user -x -d 'Jellyfin user'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] add; and contains -- jellyfin (__rimokon_args)[3]' -l api-key -d 'Paste a Jellyfin API key'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] list search recent continue browse discover' -l json -d 'As JSON'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] search recent continue browse' -l library -x -a '(__rimokon_libraries)' -d 'Just this library'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] search recent continue browse' -l limit -x -d 'At most N'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] recent' -l begun-first -d 'What you were watching before the newest'
complete -c rimokon -n '__rimokon_at library; and contains -- (__rimokon_args)[2] search' -l stdin -d 'The query from stdin'
complete -c rimokon -n '__rimokon_at plex; and contains -- (__rimokon_args)[2] servers continue' -l json -d 'As JSON'
complete -c rimokon -n '__rimokon_at plex 1; and contains -- (__rimokon_args)[2] resume bind unbind titles' -a '(__rimokon_tvs)'
complete -c rimokon -n '__rimokon_at plex 2; and contains -- (__rimokon_args)[2] titles' -a 'on off'
complete -c rimokon -n '__rimokon_at plex; and contains -- (__rimokon_args)[2] use' -l name -x -d 'Name the library'
complete -c rimokon -n __rimokon_cast_sub -a '(__rimokon_delegate __rimokon_cast)'
complete -c rimokon -n '__rimokon_at tv; and not __rimokon_sleep_args' -a '(__rimokon_delegate (__rimokon_tv_tool))'
# rimokon tv off --in <time> | --cancel: the sleep timer
complete -c rimokon -n '__rimokon_sleep_args' -l in -x -a '15m 30m 45m 1h 1h30m 2h' -d 'Turn the TV off after this long'
complete -c rimokon -n '__rimokon_sleep_args' -l cancel -d "Stop the TV's sleep timer"
complete -c rimokon -n '__rimokon_at screen' -a '(__rimokon_delegate __rimokon_screen)'


# rimokon cast <command>
complete -c __rimokon_cast -f
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -F
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l transcode -d 'Always convert with ffmpeg'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l no-subs -d 'Skip subtitles'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l audio -d 'Only the sound; desktop is what this computer plays'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play' -l bluetooth -d 'With --audio desktop: over Bluetooth instead'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l from-start -d 'Whatever place is remembered'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l at -x -d 'Start the first one there: 90, or 1:02:03'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from history' -l clear -d 'Forget all places'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l stdin -d 'Files and links from stdin, one a line'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play' -l folder -d 'Then the rest of its folder'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l library -d 'Items from a Jellyfin or Plex library'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play' -l to -x -d 'On these TVs at once (commas between)'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play' -l all -d 'On every TV at once'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l speakers -x -a '(__rimokon_speakers)' -d 'The sound, on these Sonos speakers at once (commas between)'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from play add' -l all-speakers -d 'The sound, on every Sonos speaker at once'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from vol' -a 'up down'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from speakers' -a '(__rimokon_speakers)'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from speakers' -l all-speakers -d 'All that are set up'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from vol speakers' -l json -d 'As JSON'
complete -c __rimokon_cast -n '__fish_seen_subcommand_from status' -l json -d 'As JSON'

# rimokon screen [on] [--extend|--mirror] ...: options alone mean "on", so after one only
# options follow.
# The subcommand, or "-" when options came first, or nothing yet
function __rimokon_screen_sub
    set -l t (commandline -opc)[2..-1]
    set -q t[1]; or return
    if string match -q -- '-*' $t[1]
        echo -
    else
        echo $t[1]
    end
end

function __rimokon_screen_at
    contains -- (__rimokon_screen_sub) $argv
end

# After `headless`, before its on/off/toggle: --mode, --pos and --scale take a value
function __rimokon_screen_headless_action
    set -l t (commandline -opc)[3..-1]
    while set -q t[1]
        switch $t[1]
            case --mode --pos --scale
                set -q t[2]; or return 1
                set t $t[3..-1]
            case on off toggle
                return 1
            case '*'
                set t $t[2..-1]
        end
    end
end

complete -c __rimokon_screen -f
set -l start 'test -z "$(__rimokon_screen_sub)"'

set -l streaming "$start; or __rimokon_screen_at - on extend mirror toggle"
complete -c __rimokon_screen -n $streaming -l extend -d 'The TV as an extra monitor'
complete -c __rimokon_screen -n $streaming -l mirror -d 'The TV shows this screen'
set -l sound "$start; or __rimokon_screen_at - on extend mirror toggle"
complete -c __rimokon_screen -n $sound -l audio -d 'Sound on the TV'
complete -c __rimokon_screen -n $sound -l no-audio -d 'Sound stays here'
set -l sized "$start; or __rimokon_screen_at - on extend mirror toggle headless"
complete -c __rimokon_screen -n $sized -l mode -x -a '3840x2160@60 2560x1440@60 1920x1080@60' -d 'WxH@Hz'
complete -c __rimokon_screen -n $sized -l pos -x -d 'Where the TV monitor goes'
complete -c __rimokon_screen -n $sized -l scale -x -d 'The TV monitor scale'
complete -c __rimokon_screen -n '__rimokon_screen_at audio; and test (count (commandline -opc)) -eq 2' -a 'tv local toggle'
complete -c __rimokon_screen -n '__rimokon_screen_at headless; and __rimokon_screen_headless_action' -a 'on off toggle'
complete -c __rimokon_screen -n '__rimokon_screen_at status' -l json -d 'As JSON'
complete -c __rimokon_screen -n '__rimokon_screen_at pair' -l web -d "Sunshine's own pairing page"
