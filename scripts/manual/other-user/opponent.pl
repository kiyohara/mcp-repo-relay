# The other user of run.zsh (#37, #42 to #44 of docs/dev/manual-test/): it tries
# to take the port of the upstream, as another user of this Mac would. run.zsh
# gives this text to `perl -` on standard input, so no file of it is needed
# where the user nobody can read. After __END__, standard input has one command
# per line; every command gets one line back, in a fixed form:
#
#   (at the start)       hello <uid> <effective uid> <pid>
#   bind MODE PORT       bind <result>     try once, and let the port go again
#   serve MODE PORT      serve <result>    keep it, listen, count what comes
#   report               report total=N ready=N mcp=N other=N auth=N far=N
#   close                closed            let the port go
#   quit                 bye               and end
#
# MODE: plain (127.0.0.1), rp (127.0.0.1 with SO_REUSEPORT), any (0.0.0.0) or
# v6only ([::] with IPV6_V6ONLY); all of them with SO_REUSEADDR.
# result: ok, in-use, denied or error.
# Of what comes it tells only counts: ready (a GET of the ready path), mcp (any
# request for /mcp), other (anything else, also a connection without a
# request), auth (with an Authorization header; its value is never shown). A
# connection that is not from this Mac is counted as far, and gets no answer.
#
# It writes no file and starts nothing. It ends by itself: when standard input
# ends (so also when run.zsh ends in any way), and in any case after LIFE
# seconds.
use strict;
use warnings;
use Errno qw(EACCES EADDRINUSE EINTR);
use Socket qw(:DEFAULT IPPROTO_IPV6 IPV6_V6ONLY pack_sockaddr_in6 unpack_sockaddr_in6 IN6ADDR_ANY IN6ADDR_LOOPBACK);
use constant LIFE => 300;

alarm LIFE;
$| = 1;
$SIG{PIPE} = 'IGNORE';

my ($listener, $family, %n);

sub reset_counts { %n = map { $_ => 0 } qw(total ready mcp other auth far) }

sub try_bind {
    my ($mode, $port) = @_;
    my $six = $mode eq 'v6only';
    socket(my $s, $six ? AF_INET6 : PF_INET, SOCK_STREAM, 0) or return 'error';
    setsockopt($s, SOL_SOCKET, SO_REUSEADDR, 1) or return 'error';
    if ($six) { setsockopt($s, IPPROTO_IPV6, IPV6_V6ONLY, 1) or return 'error' }
    if ($mode eq 'rp') { setsockopt($s, SOL_SOCKET, SO_REUSEPORT, 1) or return 'error' }
    my $to = $six ? pack_sockaddr_in6($port, IN6ADDR_ANY)
      : pack_sockaddr_in($port, $mode eq 'any' ? INADDR_ANY : INADDR_LOOPBACK);
    if (!bind($s, $to)) { return $! == EADDRINUSE ? 'in-use' : $! == EACCES ? 'denied' : 'error' }
    return ('ok', $s, $six);
}

# wait up to $1 seconds until one of the handles can be read
sub readable {
    my ($wait, @h) = @_;
    my $bits = '';
    vec($bits, fileno($_), 1) = 1 for @h;
    my $got = select($bits, undef, undef, $wait);
    return $got > 0 ? grep { vec($bits, fileno($_), 1) } @h : ();
}

# take one connection, count it, and answer 200 with an empty body
sub take {
    my $peer = accept(my $c, $listener) or return;
    my $near = $family ? (unpack_sockaddr_in6($peer))[1] eq IN6ADDR_LOOPBACK
      : (unpack_sockaddr_in($peer))[1] eq INADDR_LOOPBACK;
    if (!$near) { $n{far}++; close $c; return }
    $n{total}++;
    my $head = '';
    while ($head !~ /\r?\n\r?\n/ && length($head) < 65536 && readable(2, $c)) {
        sysread($c, $head, 4096, length $head) or last;
    }
    $n{ $head =~ m{\AGET /\.well-known/oauth-protected-resource HTTP/} ? 'ready' : $head =~ m{\A[A-Z]+ /mcp[ ?]} ? 'mcp' : 'other' }++;
    $n{auth}++ if $head =~ /^authorization:/mi;
    syswrite($c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
    close $c;
}

sub command {
    my ($line) = @_;
    if ($line =~ /\A(bind|serve) (plain|rp|any|v6only) ([1-9][0-9]{0,4})\z/) {
        my ($what, $mode, $port) = ($1, $2, $3);
        return "$what error" if $port < 1024 || $port > 65535 || $listener;
        my ($result, $s, $six) = try_bind($mode, $port);
        if ($what eq 'serve' && $s) {
            reset_counts();
            if (listen($s, 16)) { ($listener, $family) = ($s, $six) } else { $result = 'error' }
        }
        return "$what $result";
    }
    if ($line eq 'report') {
        # what has connected already is counted, too
        while ($listener && readable(0.3, $listener)) { take() }
        return 'report ' . join ' ', map { "$_=$n{$_}" } qw(total ready mcp other auth far);
    }
    if ($line eq 'close') { close $listener if $listener; undef $listener; return 'closed' }
    if ($line eq 'quit') { print "bye\n"; exit 0 }
    return 'unknown';
}

reset_counts();
print 'hello ', join(' ', map { $_ < 0 ? $_ + 2**32 : $_ } $< + 0, $> + 0), " $$\n";
my $in = '';
while (1) {
    for my $h (readable(undef, \*STDIN, $listener ? $listener : ())) {
        if ($listener && $h == $listener) { take(); next }
        my $got = sysread(STDIN, $in, 4096, length $in);
        next if !defined $got && $! == EINTR;
        exit 0 unless $got;
        while ($in =~ s/\A([^\n]*)\n//) { print command($1), "\n" }
    }
}
__END__
