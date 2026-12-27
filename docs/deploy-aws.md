# Deploy to AWS: a worked example

This puts the backend on one small server in Mumbai (`ap-south-1`) as the **dev**
environment, reachable from your phone and laptop. Allow about an hour the first
time; later deploys are one command.

You run every command from the repo root on your Mac. Nothing here has been
created on AWS yet.

**Status (27 Dec 2026):** the backend is `catalog` and `identity`. Production can't
go live yet; see [Moving to production](#moving-to-production).

## What you get

```
phone / browser ──► Elastic IP ──► EC2 t3.small, Docker Compose
                                   ├─ caddy      :80 :443  HTTPS, routes by path
                                   ├─ catalog    /v1/restaurants
                                   ├─ identity   /v1/auth, /v1/me
                                   ├─ postgres   PostGIS, data on the server's disk
                                   └─ redis      cache, OTPs, rate limits
ECR            Docker images, one per commit
S3 (private)   deploy files, database backups kept 14 days
Parameter Store  secrets, encrypted
```

Only ports 80 and 443 are open. There is no SSH port; shell access goes through AWS
Systems Manager.

| Cost, Mumbai, on-demand, running all month | USD |
|---|---|
| EC2 `t3.small` ($0.0224/hour) | 16.35 |
| 20 GB disk | 1.82 |
| Public IPv4 address | 3.65 |
| **Total before tax** (plus cents for ECR and S3) | **about 22** |

Prices are from the AWS price list on 27 Dec 2026. A new AWS account gets
[$100 in credits, up to $200](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/free-tier.html).

## 1. Set up your account and Mac (once)

1. Create an account at <https://aws.amazon.com>, then turn on MFA for the root user
   under **Security credentials**.
2. In **Billing and Cost Management > Budgets**, create a monthly cost budget of $30
   with your email, so a mistake can't run up a bill unnoticed.
3. In **IAM > Users**, create a user for yourself with console access and MFA. Attach
   `AdministratorAccess` and `SignInLocalDevelopmentAccess`. Use this user from now
   on, not root.
4. Install the tools and sign in. `aws login` opens your browser, so there are no
   access keys to store. It needs AWS CLI 2.32 or newer.

```sh
brew install awscli jq
brew install --cask docker-desktop session-manager-plugin   # skip docker-desktop if you have it
aws login --region ap-south-1
export AWS_REGION=ap-south-1
aws sts get-caller-identity      # should show your IAM user, not root
```

Run the `export` again in each new terminal. Run `aws login` again when the session
expires (12 hours at most).

## 2. Create the server (once)

[`deploy/aws/server.yaml`](../deploy/aws/server.yaml) describes everything above.
This takes about 5 minutes.

```sh
AMI=$(aws ssm get-parameter --query Parameter.Value --output text \
  --name /aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64)

aws cloudformation deploy --stack-name delivery-dev \
  --template-file deploy/aws/server.yaml --capabilities CAPABILITY_IAM \
  --parameter-overrides EnvName=dev ImageId="$AMI"

aws cloudformation describe-stacks --stack-name delivery-dev \
  --query 'Stacks[0].Outputs' --output table
```

Note the `Address` in the table. It stays the same when the server restarts.

> When you change this stack later, leave `ImageId` out of the command. A different
> `ImageId` replaces the server, and the database on it is lost.

## 3. Add the secrets (once)

```sh
cp deploy/env.example deploy/dev.env
echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" >> deploy/dev.env
(cd backend && go run ./cmd/idctl keygen) >> deploy/dev.env

aws ssm put-parameter --name /delivery/dev/env --type SecureString \
  --value file://deploy/dev.env
```

These are new secrets, separate from your local `.env`. Git ignores `deploy/dev.env`.
To change a setting later, edit the file, run the last command again with
`--overwrite`, and deploy.

Don't change these two after the first deploy:

- `POSTGRES_PASSWORD`: Postgres only reads it when the database is first created.
- `IDENTITY_ENC_KEY`: staff could no longer log in, because it encrypts their 2FA secrets.

## 4. Deploy

Commit your changes, then:

```sh
deploy/deploy.sh dev
```

The script builds an image named after the commit, pushes it to ECR, and tells the
server to back up the database, run migrations, and start the new version. It
finishes when every service reports healthy:

```
SERVICE    STATUS
caddy      Up Less than a second
catalog    Up 6 seconds (healthy)
identity   Up 6 seconds (healthy)
postgres   Up 11 seconds (healthy)
redis      Up 11 seconds (healthy)
Deployed. Server address: 13.x.x.x
```

There are a few seconds of downtime while services restart.

## 5. Load the sample restaurants and check it

Open a shell on the server:

```sh
aws ssm start-session --target "$(aws cloudformation describe-stacks \
  --stack-name delivery-dev --output text \
  --query "Stacks[0].Outputs[?OutputKey=='Instance'].OutputValue")"
```

On the server:

```sh
sudo -i
cd /opt/delivery
docker compose run --rm catalog seed      # "seeded 12 restaurants"
```

Back on your Mac, with your address:

```sh
curl http://13.x.x.x/healthz                                   # ok
curl "http://13.x.x.x/v1/restaurants?lat=22.5535&lng=88.3520"  # restaurants near Park Street
```

Now follow [Using the app](using-the-app.md) against this address.

## 6. Turn on HTTPS

Do this before testing from the mobile app: Android blocks plain HTTP by default, and
logins should never travel unencrypted.

1. At your domain provider, add an `A` record, such as `api-dev.yourdomain.in`,
   pointing to the server address.
2. Wait until `dig +short api-dev.yourdomain.in` prints that address.
3. In `deploy/dev.env`, set `SITE_ADDRESS=api-dev.yourdomain.in`.
4. Update the secret and deploy:

```sh
aws ssm put-parameter --name /delivery/dev/env --type SecureString \
  --value file://deploy/dev.env --overwrite
deploy/deploy.sh dev
curl https://api-dev.yourdomain.in/healthz
```

Caddy gets the certificate and renews it by itself.

## Everyday tasks

**Go back to an earlier version.** Pass its image tag, which is the first 12
characters of the commit:

```sh
deploy/deploy.sh dev 1a9633e0c2d4
```

This changes the code, not the database. If the bad version added a migration, the
`migrate` step fails because the older image doesn't have that file. Restore the
backup taken just before the bad deploy, then run the command again.

The remaining commands run on the server, in `/opt/delivery` after `sudo -i`.

**Read logs**

```sh
docker compose logs -f identity
```

**Restore a backup.** This replaces the whole database:

```sh
bucket=...                                    # "Bucket" from the stack outputs
aws s3 ls "s3://$bucket/backups/"
aws s3 cp "s3://$bucket/backups/db-....dump" restore.dump
docker compose stop catalog identity
docker compose exec -T postgres sh -c 'dropdb -U delivery --force delivery &&
  createdb -U delivery delivery && pg_restore -U delivery -d delivery --exit-on-error' < restore.dump
rm restore.dump
docker compose start catalog identity
```

Backups happen only when you deploy, which is fine for test data and not for real
customers.

**Stop paying for a while.** `aws ec2 stop-instances --instance-ids <Instance>` stops
the server charge; the disk and address still cost about $5.50 a month. Use
`start-instances` to resume. The services start by themselves.

**Delete everything**, including the database and backups:

```sh
aws s3 rm "s3://<Bucket>" --recursive
aws cloudformation delete-stack --stack-name delivery-dev
aws ssm delete-parameter --name /delivery/dev/env
```

## If something goes wrong

| What you see | What to do |
|---|---|
| `Unable to locate credentials` or `expired` | `aws login` |
| `Stack delivery-dev has no outputs` | Do step 2, or check `echo $AWS_REGION` prints `ap-south-1` |
| `ParameterNotFound` | Do step 3 |
| Deploy stops at `docker: command not found` | First-boot setup failed. On the server, read `/var/log/cloud-init-output.log` |
| A service is `unhealthy` or `Restarting` | On the server, `docker compose logs <service>`. The last line names the missing setting |
| `no SMS provider configured` | `APP_ENV` must be `dev` for now |
| No HTTPS certificate | `docker compose logs caddy`. Usually the `A` record is wrong or hasn't spread yet |

## Adding a service

When a new service lands, such as orders:

1. Copy the `catalog` block in `deploy/compose.yml` and set its command, port and settings.
2. Add its path to `deploy/caddy/Caddyfile`.
3. Add any new secret to `deploy/env.example` and to the stored parameter.

The Docker image already contains every program in `backend/cmd/`. Kafka isn't deployed
because no service uses it yet. Once orders does, add it to `compose.yml` and move the
server to `t3.medium` (about $16 a month more) by adding `InstanceType=t3.medium` to
the step 2 command, without `ImageId`. The server restarts once.

## Moving to production

**Don't take real customers on the setup above.** One server holds the only copy of the
database between deploys. These need to be in place first:

- **An SMS provider.** `identity` refuses to start with `APP_ENV=production`, because
  login codes would only go to a log file.
- **Orders, payments, dispatch and the apps**, which are still being built.
- **Your decisions** on a payment gateway, a separate AWS account for production
  (recommended, so a dev mistake can't touch it), and automatic deploys.

The proposed production setup keeps the same Docker image and changes what's around it:

| Part | Dev | Production | USD per month |
|---|---|---|---|
| Services | `t3.small` | `t3.medium`, 30 GB disk | 35 |
| Database | container | RDS PostgreSQL 16 `db.t4g.small`, 20 GB, daily backups, restore to any minute | 33 |
| Redis | container | ElastiCache Valkey `cache.t4g.micro` | 12 |
| Entry point | Caddy | Application Load Balancer | 17 plus usage |
| Public IPv4 | 1 | 3 | 11 |
| **Total before tax** | **about 22** | | **about 110** |

A standby database in a second data centre adds about $33. Kafka, SMS, maps, and
image storage and delivery are extra. RDS supports the
[PostGIS 3.4](https://docs.aws.amazon.com/AmazonRDS/latest/PostgreSQLReleaseNotes/postgresql-extensions.html)
version we develop on.

This part is a proposal, not something you can run yet: `compose.yml` would need
settings for an external database and Redis.
