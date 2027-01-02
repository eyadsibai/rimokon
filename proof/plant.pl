# Only a proof. plant.pl WHICH: these mistakes in the Mac app's remote, or in Rimokon Sound. Each has to find its place, and only one.
use strict;
use warnings;
my ($remote, $session, $converter) = ("macos/Sources/Beam/RemoteSession.swift", "macos/Sources/Sound/Session.swift", "macos/Sources/Sound/Converter.swift");
my %mistakes = (
    forgets => [
        [$remote, "self?.refused(line) }, grace: 5,", "self?.refused(line) }, grace: 2,"],
        [$remote, 'var listens: Bool { connected && nativeKeys.contains("VOICE") }', "var listens: Bool { connected }"],
        [$remote, "if listened { self.show(.over) }", "_ = listened"],
    ],
    late      => [[$remote, "if ofThePressBefore { return }", "_ = ofThePressBefore"]],
    stays     => [[$remote, "private func clearTalk() { if talk != nil { talk = nil } }", "private func clearTalk() {}"]],
    "any-key" => [[$remote, 'if key == "VOICE" { return startTalking(over: pipe) }', ""]],
    sound     => [
        [$session, "Outbox(most: talk ? .max : 2 * 48_000 * 4)", "Outbox(most: 2 * 48_000 * 4)"],
        [$converter, "converter.downmix = to.channelCount == 1 && from.channelCount == 2", ""],
    ],
);
my $which = $mistakes{$ARGV[0] // ""} or die "plant.pl: one of: @{[sort keys %mistakes]}\n";
for (@$which) {
    my ($file, $right, $wrong) = @$_;
    open my $in, "<", $file or die "$file: $!";
    my $text = do { local $/; <$in> };
    close $in;
    my $times = () = $text =~ /\Q$right\E/g;
    $times == 1 or die "plant.pl: $file has this $times times: $right\n";
    $text =~ s/\Q$right\E/$wrong/;
    open my $out, ">", $file or die "$file: $!";
    print $out $text;
    close $out or die "$file: $!";
}
