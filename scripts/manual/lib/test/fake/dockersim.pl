# A small stand-in for docker with containers that live on their own, so that
# the scripts of s2/ and leftover/ can be tried from the start to the end:
#   dockersim.pl STATE_FOLDER <docker arguments>
# A "container" is a process of its own (it goes on when the CLI is killed). It
# holds a real port of 127.0.0.1, as Docker does, from its start to its end.
# It runs only sleep, true and the fixed sh -c texts in %SH, on this Mac;
# everything else (the server, go build, the real image, the relay in a
# container) is played. It writes only in the folder of the scene: the files
# that the arguments name are checked (inside). It knows only what the scripts
# use, and how the design expects the real Docker to behave; files in
# STATE_FOLDER/knob make it behave otherwise. The scripts name the context
# ("fake"); a call without it (the hub's) is noted in STATE_FOLDER/unpinned.
use strict;
use warnings;
use Cwd ();
use Errno ();
use Fcntl qw(O_APPEND O_CREAT O_EXCL O_NOFOLLOW O_WRONLY);
use IO::Select;
use IO::Socket::INET;
use POSIX ();
use Time::HiRes qw(sleep time);

my $FK = shift // '';
# it writes and removes only in the folder of a scene (../safe.zsh)
$FK =~ m{\A/private/tmp/mrr-t\.\w{6}/w\.\w{6}/fk\z} && -d $FK && !-l $FK or die "dockersim: not the folder of a scene\n";
my ($W) = $FK =~ m{\A(.+)/fk\z};
my $GMS = 'ghcr.io/github/github-mcp-server@sha256:';
# the sh -c texts of ../../../s2/items.zsh that are run, word for word
my %SH = map { $_ => 1 } ('echo "value:$MRR_FOO"', 'echo "value:${MRR_FOO+set}"', 'trap "exit 7" TERM; echo up; sleep 300 & wait');
$| = 1;
# the text of the side container (SIDECAR in the same file), word for word: it is only played, never run
my $SIDECAR = q{echo route; cat /proc/net/route || exit 3; echo if_inet6; cat /proc/net/if_inet6 || exit 4; curl --max-time 4 -sS -o /dev/null http://192.0.2.1/ 2> /dev/null; echo "curl exit=$?"};
# the path $_[0] is in the folder of the scene, and neither it nor a folder above it is a link
sub inside {
    my $p = shift // '';
    return 0 if $p !~ m{\A\Q$W\E/} || $p =~ m{//|/\.\.?(?:/|\z)|/\z} || -l $p;
    my $up = $p =~ s{/[^/]*\z}{}r;
    return (Cwd::realpath($up) // '') eq $up ? 1 : 0;
}
for (qw(c x knob)) { die "dockersim: a link in the state folder\n" if -l "$FK/$_" }
sub knob { return -e "$FK/knob/$_[0]" }
# every file is made anew under a name of this process, never through a link, and then renamed
sub fresh { my $f = shift; sysopen(my $h, $f, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW) or die "$f: $!"; return $h }
sub put { my ($f, $t) = @_; my $n = "$f.$$.tmp"; my $h = fresh($n); print $h $t; close $h; rename($n, $f) or die "$f: $!" }
sub add { my ($f, $t) = @_; sysopen(my $h, "$FK/$f", O_WRONLY | O_CREAT | O_APPEND | O_NOFOLLOW) or die "$f: $!"; syswrite $h, $t }
sub get { open(my $h, '<', $_[0]) or return ''; local $/; my $t = <$h>; return $t // '' }
sub fail { my ($code, $text) = @_; print STDERR "$text\n"; exit $code }
if (($ARGV[0] // '') eq '--context') { fail(98, 'sim: another context') if ($ARGV[1] // '') ne 'fake'; splice @ARGV, 0, 2 }
else { add('unpinned', ($ARGV[0] // '') . "\n") }
add('log', 'docker ' . join(' ', map { s/\s+/ /gr } @ARGV) . "\n");

# every container: { id, name, labels, state, ... }
sub all { my @c; for my $d (glob "$FK/c/*") { my $n = get("$d/name"); push @c, load($d) if $n ne '' } return @c }
sub load {
    my $d = shift;
    my %l = map { split /=/, $_, 2 } split /\n/, get("$d/labels");
    return { dir => $d, id => $d =~ m{([^/]+)\z}, name => get("$d/name"), labels => \%l, state => get("$d/state"), net => get("$d/net") };
}
sub find { my $n = shift; my ($c) = grep { $_->{id} eq $n || $_->{name} eq $n } all(); return $c }
sub form {
    my ($f, $c) = @_;
    $f =~ s/\{\{\.ID\}\}/$c->{id}/g;
    $f =~ s/\{\{\.Names\}\}/$c->{name}/g;
    $f =~ s/\{\{\.State\}\}/$c->{state}/g;
    $f =~ s/\{\{\.Label "([^"]+)"\}\}/$c->{labels}{$1} \/\/ ''/ge;
    $f =~ s/\{\{\.State\.Running\}\}/$c->{state} eq 'running' ? 'true' : 'false'/ge;
    $f =~ s/\{\{\.HostConfig\.NetworkMode\}\}/$c->{net}/g;
    return $f;
}
# the process of the container has ended (or it wrote its pid not yet: then it has not)
sub ended { my $d = shift; my $p = get("$d/pid"); return $p =~ /\A\d+\z/ ? !kill(0, $p) : !-d $d }
sub gone_within { my ($c, $s) = @_; my $end = time + $s; while (time < $end) { return 1 if ended($c->{dir}); sleep 0.02 } return 0 }
# remove the folder of a container: its files, and then itself (nothing below it)
sub drop { my $d = shift; $d =~ m{\A\Q$FK\E/c/[0-9a-f]{64}\z} && !-l $d or die "dockersim: not the folder of a container\n"; unlink glob "$d/*"; rmdir $d }

my $cmd = shift // '';
if ($cmd eq 'context') { print "fake\n"; exit 0 }
if ($cmd eq 'info') { fail(1, 'no daemon') if knob('info-fails'); print get("$FK/id") || "daemon-A\n"; exit 0 }
if ($cmd eq 'version') { print knob('version-odd') ? "/a path\nof two lines\n" : "0.0.0-fake\n"; exit 0 }
if ($cmd eq 'image') {
    my $img = $ARGV[-1];
    fail(1, 'Error: No such image') if $img =~ /no-such-image/ && !knob('image-found');
    fail(1, 'Error: No such image') if $img !~ /no-such-image/ && knob('images-missing');
    fail(1, 'Error: No such image') if $img eq 'mcp-repo-relay-dev' && knob('dev-image-missing');
    fail(1, 'Error: the image cannot be looked at') if "@ARGV" =~ /Entrypoint/ && knob('image-inspect-fails');
    my $arch = 'arm64';
    print "@ARGV" =~ /Entrypoint/ ? "[\"/server/github-mcp-server\"] \"\" linux $arch\n" : "sha256:0\n";
    exit 0;
}
if ($cmd eq 'ps') {
    my ($all, $fmt, @f) = (0, '{{.ID}}');
    while (@ARGV) { my $a = shift; if ($a eq '-a') { $all = 1 } elsif ($a eq '--filter') { push @f, shift } elsif ($a eq '--format') { $fmt = shift } }
    fail(1, 'ps fails') if knob('ps-fails');
    # a container that somebody else made, with whatever key is asked for
    my @other = knob('foreign') ? map { /\Alabel=([^=]+)=(.*)/ ? { id => 'f' x 64, name => 'somebody-else', labels => { $1 => $2 }, state => 'running' } : () } @f : ();
    C: for my $c (all(), @other) {
        next if !$all && $c->{state} ne 'running';
        for (@f) {
            if (/\Aid=(.+)/) { next C if index($c->{id}, $1) != 0 }
            elsif (/\Aname=(.+)/) { next C if index($c->{name}, $1) < 0 }
            elsif (/\Alabel=([^=]+)=(.*)/) { next C if ($c->{labels}{$1} // "\0") ne $2 }
            else { fail(64, "sim: filter $_") }
        }
        print form($fmt, $c), "\n";
    }
    exit 0;
}
if ($cmd eq 'inspect') { fail(1, 'inspect fails') if knob('inspect-fails'); my $c = find($ARGV[-1]) or fail(1, 'Error: No such object'); print form($ARGV[1], $c), "\n"; exit 0 }
if ($cmd eq 'port') {
    my $c = find($ARGV[0]);
    fail(knob('port-odd') ? 0 : 1, 'Error response from daemon: No such container') if !$c || $c->{state} ne 'running';
    my $p = get("$c->{dir}/port");
    fail(1, 'no public port') if $p eq '';
    print "127.0.0.1:$p", (knob('port-no-newline') ? '' : "\n"), (knob('port-blank-line') ? "\n" : '');
    print "[::1]:$p\n" if knob('port-ipv6');
    exit 0;
}
if ($cmd eq 'stop' || $cmd eq 'kill') {
    my $t = 10;
    if ($cmd eq 'stop' && $ARGV[0] eq '-t') { shift; $t = shift }
    my $c = find($ARGV[0]) or fail(1, 'Error response from daemon: No such container');
    fail(1, "Error response from daemon: $cmd fails") if knob("$cmd-fails");
    if ($cmd eq 'stop') {
        put("$c->{dir}/term", '') if -d $c->{dir};
        if (gone_within($c, $t)) { print "$ARGV[0]\n"; exit 0 }
    }
    put("$c->{dir}/kill", '') if -d $c->{dir};
    gone_within($c, 10);
    print "$ARGV[0]\n";
    exit 0;
}
if ($cmd eq 'rm') {
    shift if $ARGV[0] eq '-f';
    fail(1, 'Error response from daemon: rm fails') if knob('rm-fails');
    my $c = find($ARGV[0]);
    if (!$c) { fail(1, 'Error response from daemon: No such container') if knob('rm-absent-1'); print STDERR "Error response from daemon: No such container: $ARGV[0]\n"; exit 0 }
    fail(1, "Error response from daemon: removal of container $c->{id} is already in progress") if -e "$c->{dir}/removing" || knob('rm-busy');
    put("$c->{dir}/keep", '');
    put("$c->{dir}/kill", '');
    gone_within($c, 10);
    drop($c->{dir});
    print "$ARGV[0]\n";
    exit 0;
}
if ($cmd eq 'exec') {
    while (@ARGV && $ARGV[0] =~ /\A-/) { my $a = shift; shift if $a eq '-e' }
    my $c = find(shift) or fail(1, 'Error: No such container');
    if ($ARGV[0] eq 'curl') { exit 7 if !-e "$c->{dir}/listening" || knob('exec-fails'); print "ok\n"; exit(knob('exec-exit-1') ? 1 : 0) }
    if ($ARGV[0] eq '/relay') {
        fail(1, 'the log cannot be read') if "@ARGV" =~ /--raw/ && knob('raw-log-fails');
        print "level=INFO msg=\"hub is ready\"\n" if !knob('hub-not-ready');
        print "level=WARN msg=\"x\" class=upstream_not_verified\n" if knob('owner-not-verified');
        print "level=INFO msg=\"upstream output\" line=\"dial tcp: lookup example.invalid: no such host\"\n" if "@ARGV" =~ /--raw/ && knob('egress-tried');
        exit 0;
    }
    fail(64, 'sim: exec');
}
fail(64, "sim: unknown command $cmd") if $cmd ne 'run';

# --- docker run ---
my (%o, @env, @labels, @vol, $image);
while (@ARGV) {
    my $a = shift;
    if ($a =~ /\A--(name|cidfile|pull|network|tmpfs|entrypoint|label|env)=(.*)\z/s) { unshift @ARGV, "--$1", $2; next }
    if ($a eq '-d' || $a eq '--rm' || $a eq '-i') { $o{$a} = 1 }
    elsif ($a eq '-e' || $a eq '--env') { push @env, shift }
    elsif ($a eq '--label') { push @labels, shift }
    elsif ($a eq '-v') { push @vol, shift }
    elsif ($a =~ /\A(?:-p|--(?:name|cidfile|pull|network|tmpfs|entrypoint))\z/) { $o{$a} = shift }
    elsif ($a =~ /\A-/) { fail(64, "sim: option $a") }
    else { $image = $a; last }
}
fail(64, 'sim: a run must not pull') if ($o{'--pull'} // '') ne 'never';
for ($o{'--cidfile'} // (), map { m{\A(.+?):/} ? $1 : '' } @vol) { fail(64, 'sim: a path outside of the scene') if !inside($_) }
fail(64, 'sim: a command that it does not know') if !known();
fail(125, 'docker: Error response from daemon: No such image') if $image =~ /no-such-image/;
fail(125, 'docker: the container name is already in use') if find($o{'--name'});
fail(125, 'docker: container ID file found') if $o{'--cidfile'} && -e $o{'--cidfile'};
fail(125, 'docker: run fails') if knob('run-fails');
my %env;
for (@env) { if (/\A([^=]+)=(.*)\z/s) { $env{$1} = $2 } elsif (exists $ENV{$_}) { $env{$_} = $ENV{$_} } }
%env = () if knob('env-lost');
$env{MRR_FOO} = '' if knob('env-invented') && grep { $_ eq 'MRR_FOO' } @env;

open(my $r, '<', '/dev/urandom') or die;
read($r, my $raw, 32);
my $id = unpack 'H*', $raw;
mkdir "$FK/c"; mkdir "$FK/x";
my $dir = "$FK/c/$id";
mkdir $dir or die;
put("$dir/labels", join("\n", @labels));
put("$dir/state", 'created');
put("$dir/net", $o{'--network'} // 'bridge');
put("$dir/name", $o{'--name'} // $id);
if ($o{'--cidfile'} && !knob('no-cidfile')) { my $h = fresh($o{'--cidfile'}); print $h $id; close $h }
sleep 0.05;
my $port;
if (defined $o{'-p'}) {
    my ($host, $want) = split /:/, $o{'-p'};
    $port = IO::Socket::INET->new(LocalAddr => $host, LocalPort => $want || 0, Listen => 16, Proto => 'tcp', ReuseAddr => 1);
    if (!$port && knob('held-port-odd')) { drop($dir); fail(125, 'docker: Error response from daemon: Ports are not available: something else') }
    if (!$port && !knob('held-port-ok')) { drop($dir); fail(125, 'docker: Error response from daemon: ports are not available: address already in use') }
    if ($port) {
        put("$dir/port", $port->sockport);
        if (knob('port-not-held')) { close $port; undef $port }
    }
}
$SIG{CHLD} = 'IGNORE'; # no zombie: the end of the container is seen at once
my $pid = fork // die;
if ($pid == 0) { container(); POSIX::_exit(0) }
if ($o{'-d'}) { sleep 0.05; print "$id\n"; exit 0 }
close $port if $port;
close STDIN;
until (-e "$FK/x/$id" && (!$o{'--rm'} || !-d $dir)) { exit 125 if !-d $FK; sleep 0.01 }
exit(knob('cli-exit-1') ? 1 : get("$FK/x/$id"));

sub container {
    POSIX::setsid();
    $0 = 'dockersim-container';
    $SIG{$_} = 'IGNORE' for qw(INT HUP TERM PIPE);
    $SIG{CHLD} = 'DEFAULT';
    if ($o{'-d'}) { open(STDIN, '<', '/dev/null'); open(STDOUT, '>', '/dev/null'); open(STDERR, '>', '/dev/null') }
    put("$dir/pid", $$);
    put("$dir/state", 'running');
    my $code = program();
    put("$dir/state", 'exited');
    if ($o{'--rm'} && !-e "$dir/keep") {
        # an automatic removal takes a while, and docker rm -f fails meanwhile
        put("$dir/removing", '');
        sleep 0.3;
        drop($dir);
    }
    put("$FK/x/$id", $code);
}

# the arguments are something that is played, or one of the few commands that are run (runs)
sub known {
    return 1 if ($o{'--entrypoint'} // '') eq '/relay' || $image =~ /\A\Q$GMS\E|no-such-image/;
    my $c = $ARGV[0] // '';
    return $c eq '/src/server' || $c eq 'go' || sidecar() || runs();
}
sub sidecar { return @ARGV == 3 && $ARGV[0] eq 'sh' && $ARGV[1] eq '-c' && $ARGV[2] eq $SIDECAR }
# the only commands that are run on this Mac
sub runs {
    my $c = $ARGV[0] // '';
    return $ARGV[1] =~ /\A[0-9]{1,4}\z/ if $c eq 'sleep' && @ARGV == 2;
    return @ARGV == 1 if $c eq 'true';
    return $c eq 'sh' && @ARGV == 3 && $ARGV[1] eq '-c' && $SH{$ARGV[2]};
}

sub program {
    my $ep = $o{'--entrypoint'} // '';
    return relay() if $ep eq '/relay';
    if ($image =~ /\A\Q$GMS\E/) { return knob('upstream-ends') ? 1 : server(0) }
    if ($ARGV[0] eq 'go') {
        return 1 if knob('build-fails');
        my ($src) = map { m{\A(.+):/src} ? $1 : () } @vol;
        inside("$src/server") or return 1;
        put("$src/server", "played\n");
        return 0;
    }
    return server($env{LISTEN_AFTER} // 0) if $ARGV[0] eq '/src/server';
    if (sidecar()) {
        # played: this text is never run here
        print "route\n";
        return 3 if knob('route-read-fails');
        print "Iface\tDestination\tGateway\n" if !knob('route-empty');
        print "eth0\t00000000\t010011AC\n" if knob('has-route');
        print "if_inet6\n";
        return 4 if knob('inet6-read-fails');
        my $lo = '00000000000000000000000000000001 01 80 10 80       lo';
        $lo =~ s/ 80 +lo/ 80 text of any kind lo/ if knob('inet6-odd');
        $lo =~ s/ 80 10 / 40 20 / if knob('inet6-other-scope');
        print "$lo\n" if !knob('inet6-empty');
        print "fe800000000000000000000000000001 02 40 20 80     eth0\n" if knob('has-inet6');
        print "if_inet6\n" if knob('heading-twice');
        print 'curl exit=', (knob('curl-28') ? 28 : 7), (knob('cut-off') ? '' : "\n");
        return 0;
    }
    # sleep, true and the texts of %SH run here, in a process group of their own; nothing else does, whatever known said
    return 126 if !runs();
    my $ps1 = "@ARGV";
    my $c = fork // die;
    setpgrp($c, $c) if $c > 0; # as the child does itself: whoever is first
    if ($c == 0) { setpgrp; $SIG{$_} = 'DEFAULT' for qw(INT HUP TERM PIPE); %ENV = (PATH => '/usr/bin:/bin', %env); exec { $ARGV[0] =~ m{/} ? $ARGV[0] : -x "/bin/$ARGV[0]" ? "/bin/$ARGV[0]" : "/usr/bin/$ARGV[0]" } @ARGV or POSIX::_exit(127) }
    $c =~ /\A[1-9][0-9]*\z/ && $c > 1 or die "dockersim: no child\n";
    my ($code, $termed, @more);
    my $limit = time + 300; # it ends by itself, also when a scene was cut short
    while (!defined $code) {
        # until waitpid returned it, $c is the child that was just started, and no other process
        if (waitpid($c, POSIX::WNOHANG()) == $c) { $code = $? & 127 ? 128 + ($? & 127) : $? >> 8; last }
        if (-e "$dir/kill" || !-d $dir || time > $limit) {
            if (getpgrp($c) == $c) { kill 'KILL', -$c } else { kill 'KILL', $c }
            waitpid $c, 0;
            $code = 137;
            last;
        }
        # the first process of a container gets only the signals that it handles
        if (-e "$dir/term" && !$termed++ && $ps1 =~ /trap/) {
            # what it started ends with the container: noted now, while the group is certainly its own
            @more = grep { /\A[1-9][0-9]*\z/ && $_ > 1 && $_ != $c } split /\n/, qx(/usr/bin/pgrep -g $c) if getpgrp($c) == $c;
            kill 'TERM', $c;
        }
        sleep 0.02;
    }
    for my $p (@more) { kill 'KILL', $p if getpgrp($p) == $c }
    return $code;
}

# a server behind the published port: before it listens (or when only the container can reach it) a connection is ended at once
sub server {
    my $after = shift;
    my $start = time;
    my $public = ($env{LISTEN_HOST} // '') ne '127.0.0.1' || knob('loopback-reached');
    my $sel = IO::Select->new($port ? $port : ());
    while (1) {
        return 137 if -e "$dir/kill" || !-d $dir || time - $start > 300;
        my $t = time - $start - $after;
        my $up = $t >= 0 && !($env{CLOSE_AFTER} && $t >= $env{CLOSE_AFTER} && !knob('listener-stays'));
        if ($up) { put("$dir/listening", '') if !-e "$dir/listening" } else { unlink "$dir/listening" }
        return 1 if $env{EXIT_AFTER} && $t >= $env{EXIT_AFTER};
        if (!$port) { sleep 0.05; next }
        next if !$sel->can_read(0.05);
        my $c = $port->accept or next;
        if (($up && $public) || knob('answers-early')) {
            sysread $c, my $b, 4096;
            print $c "HTTP/1.1 200 OK\r\nContent-Length: 3\r\nConnection: close\r\n\r\nok\n";
        }
        close $c;
    }
}

# the relay in the container of the real image: the answers to initialize and tools/list
sub relay {
    my ($conf) = map { m{\A(.+):/repo/} ? $1 : () } @vol;
    my ($tools) = get("$conf/github.toml") =~ /"X-MCP-Tools" = "([^"]+)"/;
    my @t = split /,/, $tools;
    pop @t if knob('tool-missing');
    print STDERR "mcp-repo-relay: starting the hub for \"github\"\n";
    alarm 120; # it ends by itself, also when a scene was cut short
    while (my $l = <STDIN>) {
        print '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-11-25","capabilities":{}}}', "\n" if $l =~ /"initialize"/;
        print '{"jsonrpc":"2.0","id":2,"result":{"tools":[', join(',', map { "{\"name\":\"$_\"}" } @t), "]}}\n" if $l =~ m{"tools/list"};
    }
    # a relay that does not end when its stdin does; it ends with its container
    if (knob('relay-hangs')) { sleep 0.05 until -e "$dir/kill" || !-d $dir; return 137 }
    return 0;
}
