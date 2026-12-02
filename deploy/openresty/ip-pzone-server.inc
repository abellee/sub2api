# Run before server-level HTTPS redirects and location return directives.
error_page 418 = @pzone_blocked;
if ($pzone_ip = 1) {
    return 418;
}

location @pzone_blocked {
    default_type text/plain;
    charset utf-8;
    add_header Cache-Control "no-store" always;
    # Keep the site's generic error filters from replacing this message.
    header_filter_by_lua_block { }
    body_filter_by_lua_block { }
    return 403 "因违规操作已被拦截，如为误判，请联系管理员";
}
