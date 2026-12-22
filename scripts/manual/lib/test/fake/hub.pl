# A fake hub, for hubcheck and killhub: it holds hub.lock as fd 3, answers
# health on hub.sock, and writes meta.json. It starts nothing and kills nothing.
#   hub.pl STATE_FOLDER KEY [knob=value ...]
# Knobs: metapid=N (the pid in meta.json), key=K (the key that health tells),
# pid=N (the pid that health tells), code=N (the HTTP status), lock=FILE (hold
# this file instead), bad_after=N (from the answer N+1 on, health tells another pid).
use strict;
use warnings;
use Cwd ();
use Fcntl qw(:flock O_APPEND O_CREAT O_EXCL O_NOFOLLOW O_WRONLY);
use IO::Socket::UNIX;
use POSIX ();

alarm 120; # it ends by itself, also when a scene was cut short
my ($dir, $key, @k) = @ARGV;
my ($w) = $dir =~ m{\A(/private/tmp/mrr-t\.\w{6}/w\.\w{6}/)} or die "not in the folder of a scene";
my %k = map { split /=/, $_, 2 } @k;
# what it writes is in the folder of the scene, and neither a file nor a folder above it is a link
for my $f ("$dir/hub.lock", "$dir/meta.tmp", $k{lock} // ()) {
    my $up = $f =~ s{/[^/]*\z}{}r;
    $f =~ m{\A\Q$w\E} && $f !~ m{//|/\.\.?(?:/|\z)} && !-l $f && (Cwd::realpath($up) // '') eq $up or die "a file outside of the scene";
}
sysopen(my $l, $k{lock} // "$dir/hub.lock", O_WRONLY | O_CREAT | O_APPEND | O_NOFOLLOW) or die;
if (fileno($l) != 3) { POSIX::dup2(fileno($l), 3); open($l, '>>&=', 3) or die }
flock($l, LOCK_EX | LOCK_NB) or die;
my $s = IO::Socket::UNIX->new(Local => "$dir/hub.sock", Listen => 5) or die "socket: $!";
sysopen(my $m, "$dir/meta.tmp", O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW) or die;
printf $m "{\n  \"key\": \"%s\",\n  \"hub_pid\": %d\n}\n", $key, $k{metapid} // $$;
close $m;
rename("$dir/meta.tmp", "$dir/meta.json") or die;
my $n = 0;
while (1) {
    my $c = $s->accept or next;
    while (my $line = <$c>) { last if $line =~ /^\r?$/ }
    my $pid = $k{pid} // $$;
    $pid = 1 if defined $k{bad_after} && $n++ >= $k{bad_after};
    my $body = sprintf '{"key":"%s","pid":%d}', $k{key} // $key, $pid;
    printf $c "HTTP/1.1 %d X\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", $k{code} // 200, length $body, $body;
    close $c;
}
