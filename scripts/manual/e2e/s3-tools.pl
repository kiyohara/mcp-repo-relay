#!/usr/bin/perl
# Is the answer to tools/list exactly the expected tools? For s3.sh and the
# perl of macOS (core modules only).
#
#   s3-tools.pl FILE NAMES WRITE_NAMES
#
# FILE has one JSON text per line: the answers of a relay to initialize (id 1)
# and tools/list (id 2). NAMES and WRITE_NAMES are names separated by spaces.
# It prints one line of fixed words and numbers (never a name of FILE):
#   read-only <n>        exactly the tools of NAMES, each once: exit status 0
#   no-answer            there is no such answer, or it is an error
#   not-of-the-form      an answer is not of the known form
#   more-pages           the list goes on (nextCursor)
#   not-as-expected write=<n> other=<n> missing=<n> twice=<n>
use strict;
use warnings;
use B ();
use JSON::PP ();

@ARGV == 3 or die "s3-tools: wrong arguments\n";
my ($file, $names, $write_names) = @ARGV;
sub out { print "$_[0]\n"; exit($_[1] // 1) }

open(my $h, '<:raw', $file) or out('no-answer');
my %answers;
while (my $line = <$h>) {
    next if $line =~ /\A\s*\z/;
    my $j = eval { JSON::PP::decode_json($line) };
    ref $j eq 'HASH' && ($j->{jsonrpc} // '') eq '2.0' or out('not-of-the-form');
    next if !defined $j->{id}; # a notification
    !ref $j->{id} && !$answers{ $j->{id} } or out('not-of-the-form');
    $answers{ $j->{id} } = $j;
}
for my $id (1, 2) {
    $answers{$id} && !exists $answers{$id}{error} or out('no-answer');
    ref $answers{$id}{result} eq 'HASH' or out('not-of-the-form');
}
my $result = $answers{2}{result};
!exists $result->{nextCursor} or out('more-pages');
ref $result->{tools} eq 'ARRAY' or out('not-of-the-form');

my %expected = map { $_ => 1 } split / /, $names;
my %write    = map { $_ => 1 } split / /, $write_names;
my %seen;
my ($write, $other, $twice) = (0, 0, 0);
for my $tool (@{ $result->{tools} }) {
    my $name = ref $tool eq 'HASH' ? $tool->{name} : undef;
    # a string, and not a number or true
    defined $name && !ref $name && B::svref_2object(\$name)->FLAGS & B::SVf_POK() or out('not-of-the-form');
    if ($seen{$name}++) { $twice++ }
    elsif ($expected{$name}) { }
    elsif ($write{$name}) { $write++ }
    else { $other++ }
}
my $missing = grep { !$seen{$_} } keys %expected;
$write + $other + $missing + $twice == 0 or out("not-as-expected write=$write other=$other missing=$missing twice=$twice");
out('read-only ' . scalar(keys %seen), 0);
