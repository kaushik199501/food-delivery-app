#!/usr/bin/env bash
# Runs ON the server, started by deploy.sh through SSM. Backs up the database,
# then starts the given version. Usage: server.sh <repository> <tag> <bucket> <documents-bucket> <env-parameter> <region>
set -euo pipefail
repo=$1 tag=$2 bucket=$3 documents=$4 param=$5 region=$6
export AWS_DEFAULT_REGION=$region HOME=/root
umask 077
cd /opt/delivery

aws s3 cp --only-show-errors "s3://$bucket/deploy/compose.yml" compose.yml
aws s3 cp --only-show-errors "s3://$bucket/deploy/caddy/Caddyfile" caddy/Caddyfile
chmod 755 caddy
chmod 644 caddy/Caddyfile
{
  aws ssm get-parameter --name "$param" --with-decryption --query Parameter.Value --output text
  echo "REPO=$repo"
  echo "TAG=$tag"
  echo "KYC_S3_BUCKET=$documents"
  echo "AWS_REGION=$region"
} > .env.new
mv .env.new .env

if [ -n "$(docker compose ps -q postgres)" ]; then
  dump="db-$(date -u +%Y%m%dT%H%M%SZ).dump"
  docker compose exec -T postgres pg_dump -U delivery -Fc delivery > "$dump"
  aws s3 cp --only-show-errors "$dump" "s3://$bucket/backups/$dump"
  rm "$dump"
  echo "backup: s3://$bucket/backups/$dump"
fi

aws ecr get-login-password | docker login --username AWS --password-stdin "${repo%%/*}"
docker compose pull --quiet
docker compose up -d --wait --wait-timeout 400 --remove-orphans
# Caddy only reads its config at start, and a changed file alone doesn't restart it.
docker compose exec -T caddy caddy reload --config /etc/caddy/Caddyfile
docker image prune -af --filter until=168h >/dev/null
docker compose ps --format 'table {{.Service}}\t{{.Status}}'
