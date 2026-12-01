# Run before server-level HTTPS redirects and location return directives.
if ($pzone_ip = 1) {
    return 302 https://www.pornhub.com/;
}
