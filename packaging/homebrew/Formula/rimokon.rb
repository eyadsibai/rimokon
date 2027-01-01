# Homebrew formula for Rimokon's command. The tap's copy (eyadsibai/homebrew-tap,
# Formula/rimokon.rb) is this file with the release's url and sha256 filled in;
# .github/workflows/release.yml does that for each tag.
class Rimokon < Formula
  desc "Control LG, Samsung, Android/Google and DLNA TVs and network speakers"
  homepage "https://github.com/eyadsibai/rimokon"
  url "https://github.com/eyadsibai/rimokon/archive/refs/tags/v0.0.0.tar.gz"
  sha256 "0000000000000000000000000000000000000000000000000000000000000000"
  license "MIT"
  head "https://github.com/eyadsibai/rimokon.git", branch: "main"

  # The same programs as the AUR package and the Nix flake; docs/install.md says what each is for
  depends_on "go" => :build
  depends_on "ffmpeg"

  # The formula from before the new name installs rimokon too
  conflicts_with "eyadsibai/tap/beam-tv", because: "both install rimokon"

  def install
    cd "core" do
      flags = "-s -w"
      flags += " -X github.com/eyadsibai/rimokon/core/internal/version.release=v#{version}" unless build.head?
      system "go", "build", *std_go_args(ldflags: flags), "./cmd/rimokon"
    end

    bash_completion.install ".local/share/bash-completion/completions/rimokon"
    zsh_completion.install ".local/share/zsh/site-functions/_rimokon"
    fish_completion.install ".config/fish/completions/rimokon.fish"
    (share/"rimokon").install "examples"
    (share/"rimokon/skills/rimokon").install "skills/rimokon/SKILL.md"
    # The remote app, Linux only (a Quickshell app: rimokon remote --window, rimokon cast --window).
    # rimokon finds it at ../share/rimokon/apps/linux from bin.
    return unless OS.linux?

    (share/"rimokon/apps").install "apps/linux"
    (share/"applications").install ".local/share/applications/rimokon.desktop"
  end

  def caveats
    <<~EOS
      Coming from version 0.13 or older? Your settings need a move, and some commands
      have another name:
        https://github.com/eyadsibai/rimokon/blob/main/docs/install.md#coming-from-013-or-older

      Find and pair your TVs and speakers:
        rimokon setup

      When macOS asks about incoming connections, allow rimokon so the TV can
      fetch the file.

      Optional: install yt-dlp to list YouTube search results or extract web links
      for casting:
        brew install yt-dlp

      Optional: to show full-screen messages on the TV (rimokon message):
        brew install ffmpeg-full

      The menu-bar app: brew install --cask eyadsibai/tap/rimokon

      Let an AI agent drive Rimokon: in Claude Code, /plugin marketplace add eyadsibai/rimokon
      then /plugin install rimokon@rimokon (or copy #{opt_share}/rimokon/skills/rimokon/SKILL.md
      into your agent's skills/rimokon folder if it is not installed already).
    EOS
  end

  test do
    ENV["HOME"] = testpath.to_s
    ENV["XDG_CONFIG_HOME"] = (testpath/"config").to_s
    ENV["XDG_STATE_HOME"] = (testpath/"state").to_s
    ENV["RIMOKON_NO_DISCOVERY"] = "1"

    # Only Rimokon and FFmpeg on PATH, even when the build host has yt-dlp or Python.
    ENV["PATH"] = "#{bin}:#{formula_opt_bin("ffmpeg")}"
    assert_equal [bin/"rimokon"], bin.children
    assert_match "rimokon help <command>", shell_output("#{bin}/rimokon help")
    assert_match "rimokon cast play", shell_output("#{bin}/rimokon cast --help")
    system bin/"rimokon", "tvs"
    system bin/"rimokon", "--complete", "tvs"
    assert_match "YouTube search needs yt-dlp", shell_output("#{bin}/rimokon youtube search rain 2>&1", 1)
    assert_match "_rimokon", (bash_completion/"rimokon").read
    assert_path_exists fish_completion/"rimokon.fish"
    assert_path_exists zsh_completion/"_rimokon"
    assert_path_exists share/"rimokon/skills/rimokon/SKILL.md"
    assert_path_exists share/"rimokon/apps/linux/shell.qml" if OS.linux?
  end
end
