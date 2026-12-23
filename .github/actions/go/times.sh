# Gives each tracked file and folder a time made from its git hash, and prints nothing.
# Go reuses a test result only while the files the test read keep their size and time, and a checkout gives every file a new time.
{ printf '040000 tree %s\t.\0' "$(git rev-parse 'HEAD^{tree}')"; git ls-tree -rtz HEAD; } |
  perl -0ne 'chomp; my ($mode, $id, $path) = /^(\d+) \w+ (\w+)\t(.*)$/s or next; next if $mode eq "120000" or $mode eq "160000"; my $time = hex substr $id, 0, 7; utime $time, $time, $path or die "$path: $!\n"'
