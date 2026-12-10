# m.xosting.net: the mobile hosting panel (github.com/shamshodbekdev/mobil-panel).
# Included from the platform's xosting.conf, which installs it once the
# certificate exists. __PUBLIC_IP__ is filled in by `xostingctl nginx`.
#
#   /       -> web     (Next.js PWA, 127.0.0.1:3005)
#   /api/   -> gateway (JWT check, rate limits, routing; 127.0.0.1:8096)
#   /dbadmin/ -> phpMyAdmin (ISPmanager's installation), reached signed in through
#             a one-time link from the Databases screen
upstream xosting_mobile_web     { server 127.0.0.1:3005; keepalive 16; }
upstream xosting_mobile_gateway { server 127.0.0.1:8096; keepalive 32; }

server {
    listen __PUBLIC_IP__:443 ssl;
    http2 on;
    server_name m.xosting.net;
    ssl_certificate     /etc/letsencrypt/live/m.xosting.net/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/m.xosting.net/privkey.pem;
    include snippets/xosting-ssl.conf;

    access_log /var/log/nginx/m.xosting.net.access.log;
    error_log  /var/log/nginx/m.xosting.net.error.log warn;

    limit_req_status 429;
    limit_conn_status 429;
    limit_conn xosting_conn 50;

    gzip on;
    gzip_types text/css application/javascript application/json application/manifest+json image/svg+xml;
    gzip_min_length 512;
    gzip_vary on;

    location ~ /\.(?!well-known/) { return 404; }

    # API: the gateway checks the token and applies per-user limits; nginx only
    # keeps abusive clients away. Uploads stream straight through (no buffering
    # on disk here) up to the panel's MAX_UPLOAD_MB.
    location /api/ {
        limit_req zone=xosting_api burst=60 nodelay;
        client_max_body_size 520m;
        proxy_request_buffering off;
        proxy_buffering off;
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
        proxy_pass http://xosting_mobile_gateway;
        include snippets/xosting-proxy.conf;
        proxy_set_header Connection "";
        add_header Strict-Transport-Security "max-age=31536000" always;
        add_header X-Content-Type-Options "nosniff" always;
        add_header Cache-Control "no-store" always;
    }

    # phpMyAdmin over HTTPS. The panel signs in on the server and hands the browser
    # phpMyAdmin's cookies only (see internal/dbadmin): no password reaches the phone.
    location ^~ /dbadmin/ {
        limit_req zone=xosting_web burst=200 nodelay;
        client_max_body_size 64m;
        alias /usr/share/phpMyAdmin/;
        index index.php;
        add_header Strict-Transport-Security "max-age=31536000" always;
        add_header X-Content-Type-Options "nosniff" always;
        add_header X-Frame-Options "SAMEORIGIN" always;
        add_header Referrer-Policy "no-referrer" always;

        location ~ ^/dbadmin/(setup|libraries|templates|vendor|sql|doc|tmp)/ { return 404; }
        location ~ ^/dbadmin/(.+\.php)$ {
            alias /usr/share/phpMyAdmin/$1;
            fastcgi_pass unix:/var/run/php-fpm.apache.sock;
            include fastcgi_params;
            fastcgi_param SCRIPT_FILENAME /usr/share/phpMyAdmin/$1;
            fastcgi_param HTTPS on;
            fastcgi_read_timeout 300s;
        }
    }

    # hashed build output never changes
    location /_next/static/ {
        limit_req zone=xosting_web burst=200 nodelay;
        proxy_pass http://xosting_mobile_web;
        include snippets/xosting-proxy.conf;
        proxy_set_header Connection "";
        add_header Strict-Transport-Security "max-age=31536000" always;
        add_header Cache-Control "public, max-age=31536000, immutable" always;
    }

    # the app sets its own CSP and security headers
    location / {
        limit_req zone=xosting_web burst=60 nodelay;
        client_max_body_size 1m;
        proxy_pass http://xosting_mobile_web;
        include snippets/xosting-proxy.conf;
        proxy_set_header Connection "";
        add_header Strict-Transport-Security "max-age=31536000" always;
    }
}
