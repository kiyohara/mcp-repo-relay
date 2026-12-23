# Runs the program that comes on standard input (up to __END__) after a change:
# the file $ARGV[0] has Perl that changes it in $_, and dies when there is
# nothing to change. The rest of standard input is left for the program.
use strict;
use warnings;

my $knob = shift;
$knob =~ m{\A/private/tmp/mrr-t\.\w{6}/w\.\w{6}/fk/knob/patch\z} or die "not the knob of a scene";
alarm 60; # when the program sets no other time, it still ends
my $text = '';
while (my $line = <STDIN>) {
    last if $line eq "__END__\n";
    $text .= $line;
}
my $change = do { local $/; open(my $f, '<', $knob) or die; <$f> };
for ($text) { eval "$change; 1" or die "the change failed: $@" }
eval "$text; 1" or die "the program failed: $@";
