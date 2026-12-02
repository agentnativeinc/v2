#!/bin/sh
# Fails when a tracked file names a service behind the site, a deployment, an internal note or the tool
# that wrote a change. This repo is public; say "the site" or "storage" instead.
# The words are kept as sha1 hashes so this list doesn't publish them. To add one: printf %s word | shasum
# A line that must keep such a word ends with public-ok(YYYY-MM-DD): reason. It fails after that date.
set -eu

# shellcheck disable=SC2016 # the single-quoted text is perl, not shell
git ls-files -z -- . ':!web/package-lock.json' ':!*.woff2' ':!*.png' |
  xargs -0 perl -MDigest::SHA=sha1_hex -MPOSIX=strftime -ne '
    BEGIN {
      %bad = map { $_ => 1 } qw(
        bee0c1a4bc75e08ede7e0b1ea878cb12fc64a4c8 587f4e29462d98f6d3a80add18057088cb139b6c
        f036f579066ad71bd653f5a6418dbede5b500370 c48ff8be701941b4ac1159762b25e4bd371d8141
        1f87c5ad4ee4a6c443ea7a524e6bce58f30daab7 244af7a99af798322815a0196752c4152c412c43
        884950a05fe822dddee8030304783e21cdc2b246 951dd6be3a80c9251574a9ce0b8dc6837ac0aa77
        2ef7ced9bff453c6455a02735422005a47e6c3b6 5cdc8d1d6ea0075b989186775a17b62d287f7a8b
        724c84717ed09b70cc647f8b0a25f708d8d19ad8 4a440870beed2e381e8dfdb44714db94d72b5f29
        f82add1a990f7f79abdf63ba51465a35caa89e41 2f45a9f37a20a870d284cd13078908cb1c70871d
        a50126cc2d6c726de0ca203c3b659f658d356173
      );
      $today = strftime("%Y-%m-%d", gmtime);
      $fail = 0;
    }
    if (/public-ok\((\d{4}-\d\d-\d\d)\): \S/) {
      if ($1 lt $today) { print "$ARGV:$.: public-ok expired on $1; drop the word or ask for a new date\n"; $fail = 1 }
    } else {
      for my $w (/[A-Za-z0-9]+/g) {
        next unless $bad{sha1_hex(lc $w)};
        print "$ARGV:$.: \"$w\" names a private service, deployment, internal note or tool; say \"the site\" or \"storage\", or drop it\n";
        $fail = 1;
      }
    }
    close ARGV if eof;
    END { exit $fail }
  '
