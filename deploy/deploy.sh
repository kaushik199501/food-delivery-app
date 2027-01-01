#!/usr/bin/env bash
# Builds the current commit and deploys it to an AWS environment.
#   deploy/deploy.sh dev              build, push and deploy this commit
#   deploy/deploy.sh dev <version>    redeploy a version already pushed (rollback)
# Needs: AWS CLI signed in, Docker, and the stack from deploy/aws/server.yaml.
set -euo pipefail
cd "$(dirname "$0")/.."

env=${1:?usage: deploy/deploy.sh <environment> [version]}
stack="delivery-$env"
region=${AWS_REGION:-ap-south-1}
export AWS_REGION=$region AWS_DEFAULT_REGION=$region

out() {
  aws cloudformation describe-stacks --stack-name "$stack" \
    --query "Stacks[0].Outputs[?OutputKey=='$1'].OutputValue" --output text
}
repo=$(out Repository) bucket=$(out Bucket) documents=$(out DocumentsBucket) instance=$(out Instance)
if [ -z "$instance" ] || [ "$instance" = None ]; then
  echo "Stack $stack has no outputs; create it first (docs/deploy-aws.md, step 2)." >&2
  exit 1
fi

if [ $# -ge 2 ]; then
  tag=$2
else
  if [ -n "$(git status --porcelain)" ]; then
    echo "Commit your changes first: images are named after the commit." >&2
    exit 1
  fi
  tag=$(git rev-parse --short=12 HEAD)
  aws ecr get-login-password | docker login --username AWS --password-stdin "${repo%%/*}"
  docker buildx build --platform linux/amd64 --push -t "$repo:backend-$tag" -f docker/backend.Dockerfile .
  # Empty URLs make the website and dashboards call the backend on their own address (see Caddyfile).
  for app in web restaurant admin; do
    docker buildx build --platform linux/amd64 --push -t "$repo:$app-$tag" -f docker/web.Dockerfile \
      --build-arg APP=$app --build-arg NEXT_PUBLIC_REALTIME_URL=/ \
      --build-arg NEXT_PUBLIC_IDENTITY_URL= --build-arg NEXT_PUBLIC_CATALOG_URL= \
      --build-arg NEXT_PUBLIC_ORDERS_URL= --build-arg NEXT_PUBLIC_DISPATCH_URL= \
      --build-arg NEXT_PUBLIC_LEDGER_URL= --build-arg NEXT_PUBLIC_NOTIFY_URL= \
      --build-arg NEXT_PUBLIC_PARTNER_URL=/partner .
  done
fi

for f in compose.yml caddy/Caddyfile server.sh; do
  aws s3 cp --only-show-errors "deploy/$f" "s3://$bucket/deploy/$f"
done

echo "Deploying $tag to $env..."
run="cloud-init status --wait >/dev/null; aws s3 cp --only-show-errors s3://$bucket/deploy/server.sh /opt/delivery/server.sh --region $region && bash /opt/delivery/server.sh $repo $tag $bucket $documents /delivery/$env/env $region"
id=$(aws ssm send-command --instance-ids "$instance" --document-name AWS-RunShellScript \
  --comment "deploy $tag" --parameters "commands=[\"$run\"]" --query Command.CommandId --output text)

status=Pending
while [ "$status" = Pending ] || [ "$status" = InProgress ] || [ "$status" = Delayed ]; do
  sleep 5
  # The invocation can take a moment to appear after send-command.
  status=$(aws ssm get-command-invocation --command-id "$id" --instance-id "$instance" \
    --query Status --output text 2>/dev/null || echo Pending)
done
aws ssm get-command-invocation --command-id "$id" --instance-id "$instance" \
  --query '[StandardOutputContent,StandardErrorContent]' --output text
if [ "$status" != Success ]; then
  echo "Deploy failed: $status" >&2
  exit 1
fi
echo "Deployed $tag. Server address: $(out Address)"
