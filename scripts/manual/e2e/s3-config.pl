#!/usr/bin/perl
# Writes the files of s3.sh, for the perl of macOS (core modules only). Every
# value is quoted for the format that it goes into. A failure is one fixed
# line on stderr (never a value of a file) and the exit status 1.
#
#   s3-config.pl github TEMPLATE REF_FILE OUT
#       the definition github: the preset (internal/preset/github.toml.example)
#       with the reference of REF_FILE, X-MCP-Readonly and idle_timeout = "2h".
#       The reference goes from file to file: not into an argument, a variable
#       of the environment or an output.
#   s3-config.pl selftest BINARY OUT
#       a definition with the fake upstream of internal/hub's test binary
#       (no secret: a dummy token)
#   s3-config.pl json FILE FRONT HOST
#   s3-config.pl toml FILE FRONT HOST
#       change the configuration of a host in place: its one server
#       github-op-integrated starts FRONT, and selftest-HOST is added
#   s3-config.pl new OUT
#       what comes from stdin
#
# github, selftest and new make a new file: they fail when there is something
# at OUT, a symbolic link included. The folders above a file are not looked at
# here (s3.sh does).
use strict;
use warnings;
use Fcntl qw(O_CREAT O_EXCL O_NOFOLLOW O_RDONLY O_TRUNC O_WRONLY S_ISREG);
use JSON::PP ();

my $SERVER = 'github-op-integrated';
my $cmd = shift // '';

sub stop { print STDERR "s3-config: $_[0]\n"; exit 1 }
sub slurp {
    my ($file, $what) = @_;
    open(my $h, '<:raw', $file) or stop("$what cannot be read");
    local $/;
    return scalar(<$h>) // '';
}
sub put_new { return put(@_, O_CREAT | O_EXCL) }
sub put {
    my ($file, $text, $how) = @_;
    sysopen(my $h, $file, O_WRONLY | O_NOFOLLOW | ($how // O_TRUNC), 0600) or stop('a file could not be written');
    binmode $h;
    print {$h} $text and close $h or stop('a file could not be written');
    slurp($file, 'a written file') eq $text or stop('a file was not written whole');
}
# a TOML basic string
sub toml {
    my $s = shift;
    $s =~ /[\x00-\x1f\x7f]/ and stop('a value has a control character');
    $s =~ s/([\\"])/\\$1/g;
    return "\"$s\"";
}

if ($cmd eq 'github' && @ARGV == 3) {
    my ($template, $ref_file, $out) = @ARGV;
    # Not all of the rules of the harness (internal/e2e/reffile.go): a regular
    # file of the user, one line, of the usual form, as there; the mode must be
    # 0600, as make-ref-file.sh makes it (the harness also takes 0400); and it is
    # not looked at whether the file is outside of the working tree.
    sysopen(my $h, $ref_file, O_RDONLY | O_NOFOLLOW) or stop('the reference file cannot be read (or is a link)');
    my @st = stat $h;
    S_ISREG($st[2]) && $st[4] == $> or stop('the reference file is not a regular file of yours');
    ($st[2] & 07777) == 0600 or stop('the mode of the reference file is not 0600');
    $st[7] <= 4096 or stop('the reference file is too long');
    my $ref = do { local $/; <$h> } // '';
    $ref =~ s/\n\z//;
    $ref =~ m{\Aop://[^/\x00-\x1f\x7f]+/[^/\x00-\x1f\x7f]+/[^/\x00-\x1f\x7f]+(?:/[^/\x00-\x1f\x7f]+)?\z}
      or stop('the reference file does not hold one line of the form op://<vault>/<item>/<field>');
    my $text = slurp($template, 'the preset');
    my $quoted = toml($ref);
    ($text =~ s{^GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>"$}{GITHUB_TOKEN = $quoted}mg) == 1
      or stop('the preset has no line for the reference, or more than one');
    ($text =~ s{^# ("X-MCP-Readonly" = "true")$}{$1}mg) == 1
      or stop('the preset has no line for read-only use, or more than one');
    $text !~ /^\[lifecycle\]/m or stop('the preset has a [lifecycle] already');
    put_new($out, "$text\n[lifecycle]\nidle_timeout = \"2h\"\n");
} elsif ($cmd eq 'selftest' && @ARGV == 2) {
    my ($binary, $out) = @ARGV;
    my $command = toml($binary);
    put_new($out, <<"EOF");
# The fake upstream of internal/hub's test binary. No secret.
[upstream]
kind = "exec"
command = $command
args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "\${port}"]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"

[inject.headers]
"Authorization" = "Bearer github_pat_dummyMANUAL"

[inject.env]
FAKE_UPSTREAM_MAX_LIFETIME = "3h"
EOF
} elsif ($cmd eq 'new' && @ARGV == 1) {
    binmode STDIN;
    put_new($ARGV[0], do { local $/; <STDIN> } // '');
} elsif ($cmd eq 'json' && @ARGV == 3) {
    my ($file, $front, $host) = @ARGV;
    my $j = eval { JSON::PP->new->utf8->decode(slurp($file, 'a configuration')) };
    ref $j eq 'HASH' && ref $j->{mcpServers} eq 'HASH' or stop('a configuration is not of the known form');
    my $s = $j->{mcpServers};
    # what an earlier host of the same file got
    delete @$s{ grep { /\Aselftest-/ } keys %$s };
    keys %$s == 1 && ref $s->{$SERVER} eq 'HASH' && !ref $s->{$SERVER}{command} && defined $s->{$SERVER}{command}
      or stop("a configuration does not have $SERVER as its only server");
    $s->{$SERVER}{command} = $front;
    $s->{$SERVER}{args} = [$host, 'github'];
    $s->{"selftest-$host"} = { type => 'stdio', command => $front, args => [$host, "selftest-$host"] };
    put($file, JSON::PP->new->utf8->pretty->canonical->encode($j));
} elsif ($cmd eq 'toml' && @ARGV == 3) {
    my ($file, $front, $host) = @ARGV;
    my $text = slurp($file, 'a configuration');
    my @servers = $text =~ /^\s*\[\s*mcp_servers\s*\.\s*([^\]]+?)\s*\]/mg;
    @servers == 1 && $servers[0] eq $SERVER && ($text =~ /mcp_servers/g) == 1
      or stop("a configuration does not have $SERVER as its only server");
    my ($before, $table, $after) = $text =~ /\A(.*^\[mcp_servers\.\Q$SERVER\E\]\n)(.*?)(^\s*\[.*)?\z/ms
      or stop('a configuration is not of the known form');
    $after //= '';
    $table .= "\n" if $table !~ /\n\z/;
    my $command = toml($front);
    $table !~ /^\s*args\s*=/m && ($table =~ s/^command = "[^"\n]*"$/command = $command\nargs = ["$host", "github"]/mg) == 1
      or stop('a configuration is not of the known form');
    # the relay may wait 140 s for a hub of kind docker (README 5.1)
    ($table =~ s/^startup_timeout_sec = \d+$/startup_timeout_sec = 150/mg) == 1
      or stop('a configuration is not of the known form');
    my $more = "\n[mcp_servers.selftest-$host]\ncommand = $command\nargs = [\"$host\", \"selftest-$host\"]\nstartup_timeout_sec = 150\n";
    put($file, "$before$table" . ($after eq '' ? '' : "\n$after") . $more);
} else {
    stop('wrong arguments');
}
