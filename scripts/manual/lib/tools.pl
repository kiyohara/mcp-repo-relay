#!/usr/bin/perl
# Small tools of the scripts under scripts/manual/, for the perl of macOS (core
# modules only). They print fixed forms; none of them sends a signal.
#
#   tools.pl bind-once PORT [rp]   bind once to 127.0.0.1:PORT and report it
#                                  (rp also sets SO_REUSEPORT)
#   tools.pl bind-poll PORT [rp]   try every 1 ms, for up to 180 s, and print
#                                  the time of the first bind that succeeds
#   tools.pl hold                  listen on a free 127.0.0.1 port for 120 s
#   tools.pl probe PORT [SECONDS]  one HTTP request to 127.0.0.1:PORT: prints
#                                  answered, eof, reset, refused, timeout or error
#   tools.pl timed CMD...          run CMD, print how and when it ended
#   tools.pl stamped CMD...        print the time, then become CMD
#   tools.pl now                   the time (seconds since the epoch)
#   tools.pl epoch TIME            an RFC 3339 time, or the lstart of ps (local
#                                  time), as seconds since the epoch
#   tools.pl json FILE KEY...      the value at KEY... of a JSON file
#   tools.pl initialized FILE      "ok" when the answer 1 of a JSON-lines file
#                                  is a result of initialize
#   tools.pl toolnames FILE        the tool names in the answer 2 of that file
#   tools.pl portform FILE         the output of docker port, byte for byte, as
#                                  the hub reads it (parseDockerPort in
#                                  internal/upstream/docker.go): "<form> <port>
#                                  <lines> <lines with [>"; the form is loopback
#                                  (one line 127.0.0.1:<port>), empty or other
use strict;
use warnings;
use Errno qw(EINTR);
use POSIX ();
use Socket;
use Time::HiRes qw(sleep time);

$| = 1;
my $cmd = shift // '';

sub tcp_socket {
    my ($mode) = @_;
    socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n";
    setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or die "setsockopt: $!\n";
    if ($mode eq 'rp') { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or die "setsockopt: $!\n" }
    return $s;
}

sub loopback { return pack_sockaddr_in($_[0], inet_aton('127.0.0.1')) }

if ($cmd eq 'bind-once') {
    my ($port, $mode) = (@ARGV, '');
    my $s = tcp_socket($mode);
    print "bind ($mode): ", (bind($s, loopback($port)) ? 'ok (the port was free)' : "$!"), "\n";
} elsif ($cmd eq 'bind-poll') {
    my ($port, $mode) = (@ARGV, '');
    my $start = time;
    printf "poll-start=%.6f\n", $start;
    while (time - $start < 180) {
        my $s = tcp_socket($mode);
        if (bind($s, loopback($port))) { printf "bound=%.6f\n", time; exit 0 }
        close $s;
        sleep 0.001;
    }
    print "not bound within 180 s\n";
    exit 1;
} elsif ($cmd eq 'hold') {
    my $s = tcp_socket('');
    bind($s, loopback(0)) or die "bind: $!\n";
    listen($s, 16) or die "listen: $!\n";
    my ($port) = unpack_sockaddr_in(getsockname($s));
    print "holding 127.0.0.1:$port\n";
    sleep 120;
} elsif ($cmd eq 'probe') {
    my ($port, $limit) = (@ARGV, 5);
    my $end = time + $limit;
    local $SIG{PIPE} = 'IGNORE';
    local $SIG{ALRM} = sub { print "timeout\n"; exit 0 };
    Time::HiRes::alarm($limit);
    socket(my $s, PF_INET, SOCK_STREAM, 0) or die "socket: $!\n";
    my $class = sub {
        my $e = $! + 0;
        return $e == Errno::ECONNREFUSED() ? 'refused'
          : ($e == Errno::ECONNRESET() || $e == Errno::EPIPE()) ? 'reset' : 'error';
    };
    connect($s, loopback($port)) or do { print $class->(), "\n"; exit 0 };
    defined(syswrite($s, "GET / HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n")) or do { print $class->(), "\n"; exit 0 };
    my $n = sysread($s, my $buf, 5);
    print defined($n) ? ($n == 0 ? 'eof' : $buf =~ /\AHTTP/ ? 'answered' : 'error') : $class->(), "\n";
} elsif ($cmd eq 'timed') {
    my $r = system { $ARGV[0] } @ARGV;
    my ($t, $s, $e) = (time, $?, $!);
    if ($r == -1) { print "not started: $e\n"; exit 1 }
    printf "%s end=%.6f\n", (($s & 127) ? 'signal=' . ($s & 127) : 'exit=' . ($s >> 8)), $t;
} elsif ($cmd eq 'stamped') {
    printf "sent=%.6f\n", time;
    exec { $ARGV[0] } @ARGV or die "exec: $!\n";
} elsif ($cmd eq 'now') {
    printf "%.6f\n", time;
} elsif ($cmd eq 'epoch') {
    require Time::Local;
    my $t = shift // '';
    if ($t =~ /\A(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d):(\d\d)(\.\d+)?(?:Z|([+-])(\d\d):(\d\d))\z/) {
        my $e = Time::Local::timegm($6, $5, $4, $3, $2 - 1, $1);
        $e -= ($8 eq '-' ? -1 : 1) * ($9 * 3600 + $10 * 60) if defined $8;
        printf "%.6f\n", $e + ($7 // 0);
    } elsif ($t =~ /\A\s*\w{3}\s+(\w{3})\s+(\d+)\s+(\d+):(\d+):(\d+)\s+(\d{4})\s*\z/) {
        my %m;
        @m{qw(Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec)} = 0 .. 11;
        exit 1 unless exists $m{$1};
        printf "%.6f\n", Time::Local::timelocal($5, $4, $3, $2, $m{$1}, $6);
    } else {
        exit 1;
    }
} elsif ($cmd eq 'json') {
    require JSON::PP;
    my $j = JSON::PP::decode_json(slurp(shift));
    for my $k (@ARGV) {
        exit 1 unless ref $j eq 'HASH' && exists $j->{$k};
        $j = $j->{$k};
    }
    exit 1 if ref $j || !defined $j;
    print "$j\n";
} elsif ($cmd eq 'initialized') {
    my $a = answer(shift, 1);
    my $ok = $a && ref $a->{result} eq 'HASH' && $a->{result}{protocolVersion};
    print $ok ? "ok\n" : "no\n";
} elsif ($cmd eq 'toolnames') {
    my $a = answer(shift, 2);
    exit 1 unless $a && ref $a->{result} eq 'HASH' && ref $a->{result}{tools} eq 'ARRAY';
    print map { "$_\n" } sort map { $_->{name} } @{ $a->{result}{tools} };
} elsif ($cmd eq 'portform') {
    my $b = slurp(shift) // '';
    my ($form, $port) = $b eq '' ? ('empty', '-') : ('other', '-');
    ($form, $port) = ('loopback', $1) if $b =~ /\A127\.0\.0\.1:([1-9][0-9]{0,4})\n\z/ && $1 <= 65535;
    my @l = grep { $_ ne '' } split /[\r\n]/, $b;
    print "$form $port ", scalar(@l), ' ', scalar(grep { /\[/ } @l), "\n";
} else {
    print STDERR "tools.pl: unknown command\n";
    exit 64;
}

sub slurp {
    open(my $f, '<', $_[0]) or exit 1;
    local $/;
    return scalar <$f>;
}

# the JSON-RPC answer with the id $id in a file of one JSON text per line
sub answer {
    my ($file, $id) = @_;
    require JSON::PP;
    for my $line (split /\n/, slurp($file)) {
        my $j = eval { JSON::PP::decode_json($line) };
        return $j if ref $j eq 'HASH' && ($j->{id} // '') eq $id;
    }
    return;
}
