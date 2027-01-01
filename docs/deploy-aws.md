# Deploy to AWS: a worked example

This puts the whole app on one small server in Mumbai (`ap-south-1`) as the **dev**
environment, reachable from any phone or laptop. Allow about an hour the first time;
later deploys are one command.

You run every command from the repo root on your Mac. Nothing here has been
created on AWS yet.

**Status (1 Jan 2027):** all seven services, the customer website and both dashboards deploy this way. The
mobile apps connect to it but are installed separately (step 7). Production can't go
live yet; see [Moving to production](#moving-to-production).

## What you get

```
phones, browsers ──► Elastic IP ──► EC2 t3.small, Docker Compose
                                    └─ caddy :80 :443, automatic HTTPS
                                       ├─ <domain>             customer website
                                       ├─ api.<domain>         seven Go services
                                       ├─ restaurant.<domain>  restaurant dashboard
                                       └─ admin.<domain>       admin panel
                                    postgres, redis, kafka (not reachable from outside)
ECR              Docker images, four per version
S3 (private)     one bucket for deploy files and database backups (kept 14 days),
                 one for sign-up documents, doorstep and complaint photos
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
The whole app used about 700 MB of memory when idle, so 2 GB is enough for testing. If it
gets slow, see [Use a bigger server](#everyday-tasks).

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

## 3. Choose the address and add the secrets (once)

The customer website uses the domain name itself. Three more addresses sit under it: `api.`,
`restaurant.` and `admin.`. Pick one of these:

- **Your own domain.** At your domain provider, add four `A` records, all pointing to the
  server address: `dev`, `api.dev`, `restaurant.dev` and `admin.dev`. Then `DOMAIN` is
  `dev.yourdomain.in`. Wait until `dig +short dev.yourdomain.in` and
  `dig +short api.dev.yourdomain.in` both print the address.
- **No domain yet.** The free service [sslip.io](https://sslip.io) turns any address into a
  name. For `13.200.1.2`, `DOMAIN` is `13-200-1-2.sslip.io`, with no records to add. It's
  shared by many people, so a certificate may be refused at busy times.

```sh
cp deploy/env.example deploy/dev.env      # then open it and fill in DOMAIN=
echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" >> deploy/dev.env
echo "INTERNAL_API_KEY=$(openssl rand -hex 32)" >> deploy/dev.env
echo "PAYMENTS_WEBHOOK_SECRET=$(openssl rand -hex 32)" >> deploy/dev.env
echo "NOTIFY_UNSUBSCRIBE_SECRET=$(openssl rand -hex 32)" >> deploy/dev.env
echo "GIFT_CARD_SECRET=$(openssl rand -hex 32)" >> deploy/dev.env
go -C backend run ./cmd/idctl keygen >> deploy/dev.env

aws ssm put-parameter --name /delivery/dev/env --type SecureString \
  --value file://deploy/dev.env
```

These are new secrets, separate from your local `.env`. Git ignores `deploy/dev.env`.
To change a setting later, edit the file, run the last command again with
`--overwrite`, and deploy.

Don't change these four after the first deploy:

- `POSTGRES_PASSWORD`: Postgres only reads it when the database is first created.
- `IDENTITY_ENC_KEY`: staff could no longer log in, because it encrypts their 2FA secrets.
- `KYC_ENCRYPTION_KEY`: the bank and ID numbers restaurants and riders gave could no longer
  be read.
- `GIFT_CARD_SECRET`: unused gift cards would stop working, and so would the message checks set up
  in restaurants' tills.

## 4. Deploy

Commit your changes, then:

```sh
deploy/deploy.sh dev
```

The script builds four images named after the commit, pushes them to ECR, and tells the
server to back up the database, run migrations, and start the new version. The first
build is slow, because your Mac's processor differs from the server's. It finishes when
every service reports healthy:

```
SERVICE          STATUS
admin-web        Up 15 seconds (healthy)
catalog          Up 20 seconds (healthy)
...
restaurant-web   Up 15 seconds (healthy)
Deployed 1a9633e0c2d4. Server address: 13.200.1.2
```

The app is down for up to a minute while services restart.

## 5. Load the sample restaurants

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

Back on your Mac, with your own domain:

```sh
curl https://api.dev.yourdomain.in/healthz                                   # ok
curl "https://api.dev.yourdomain.in/v1/restaurants?lat=22.5535&lng=88.3520"  # restaurants near Park Street
```

## 6. Create the logins

> Don't run `idctl demo` on this server. Its passwords are written in `docs/demo.md`, and
> this server is on the public internet.

On the server, choose your own passwords of at least 12 characters:

```sh
idctl() { docker compose run --rm -e IDCTL_PASSWORD identity idctl "$@"; }
read -rsp "Password: " IDCTL_PASSWORD && export IDCTL_PASSWORD

idctl create-staff -email you@example.in -name "Your Name" -role admin
idctl create-staff -email owner@example.in -name "Owner" -role restaurant_owner \
  -scope <restaurant id>
idctl create-rider -phone 98XXXXXXXX -name "Ravi" -dob 1998-04-02
```

The restaurant id is the `id` in the restaurant list from step 5. Log in to both dashboards
now, because an account has no 2FA until its first login.

Restaurants can also sign themselves up from the website or the dashboard's login page, and riders enter their
documents in the app. Use only made-up details on this server: the ID and bank checks are
simulated.

- Customer website: `https://dev.yourdomain.in`
- Admin panel: `https://admin.dev.yourdomain.in`
- Restaurant dashboard: `https://restaurant.dev.yourdomain.in`

## 7. Point the mobile apps at the server

In `apps/customer/.env` and `apps/rider/.env`, set every URL to the same address, with no
port:

```sh
EXPO_PUBLIC_CATALOG_URL=https://api.dev.yourdomain.in
EXPO_PUBLIC_IDENTITY_URL=https://api.dev.yourdomain.in
EXPO_PUBLIC_ORDERS_URL=https://api.dev.yourdomain.in
EXPO_PUBLIC_DISPATCH_URL=https://api.dev.yourdomain.in
EXPO_PUBLIC_REALTIME_URL=https://api.dev.yourdomain.in
EXPO_PUBLIC_LEDGER_URL=https://api.dev.yourdomain.in
EXPO_PUBLIC_NOTIFY_URL=https://api.dev.yourdomain.in
```

In `apps/rider/.env` you can also set `EXPO_PUBLIC_SUPPORT_PHONE`, the number riders reach
from the SOS screen.

Then start them as in [demo.md, step 3](demo.md#3-put-the-apps-on-android-phones). The
phones no longer need to be on your Wi-Fi to reach the backend. Login codes aren't sent by
SMS yet; read them on the server:

```sh
docker compose logs --since 10m identity | grep OTP
```

Phone notifications are only recorded, in the admin panel under **Messages**. To send real
ones, set up an Expo (EAS) project for both apps, then set `NOTIFY_PUSH=expo` and
`EXPO_ACCESS_TOKEN` in `deploy/dev.env`.

Now follow [Using the app](using-the-app.md).

## Everyday tasks

**Go back to an earlier version.** Pass the version, which is the
first 12 characters of the commit:

```sh
deploy/deploy.sh dev 1a9633e0c2d4
```

The last 10 versions are kept. This changes the code, not the database. If the bad
version added a migration, the `migrate` step fails because the older version doesn't
have that file. Restore the backup taken just before the bad deploy, without the last
command below, and then run this one again.

The remaining commands run on the server, in `/opt/delivery` after `sudo -i`.

**Read logs**

```sh
docker compose logs -f orders
```

**Restore a backup.** This replaces the whole database:

```sh
bucket=...                                    # "Bucket" from the stack outputs
aws s3 ls "s3://$bucket/backups/"
aws s3 cp "s3://$bucket/backups/db-....dump" restore.dump
docker compose stop catalog identity orders dispatch realtime ledger notify
docker compose exec -T postgres sh -c 'dropdb -U delivery --force delivery &&
  createdb -U delivery delivery && pg_restore -U delivery -d delivery --exit-on-error' < restore.dump
rm restore.dump
docker compose up -d --wait
```

Sign-up documents, doorstep and complaint photos (in their own bucket) and dish photos (on the server's disk) aren't part
of these backups.
Backups happen only when you deploy, which is fine for test data and not for real
customers. A restore also brings back accounts that people have deleted since the backup; see
[Account erasures after a restore](runbooks/backup-restore.md#account-erasures-after-a-restore).

**Use a bigger server.** `t3.medium` has 4 GB of memory and costs about $16 a month more.
The server restarts once:

```sh
aws cloudformation deploy --stack-name delivery-dev \
  --template-file deploy/aws/server.yaml --capabilities CAPABILITY_IAM \
  --parameter-overrides InstanceType=t3.medium
```

**Stop paying for a while.** `aws ec2 stop-instances --instance-ids <Instance>` stops
the server charge; the disk and address still cost about $5.50 a month. Use
`start-instances` to resume. The services start by themselves.

**Delete everything**, including the database, backups and uploaded documents:

```sh
aws s3 rm "s3://<Bucket>" --recursive
aws s3 rm "s3://<DocumentsBucket>" --recursive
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
| No HTTPS certificate | `docker compose logs caddy`. Usually an `A` record is wrong or hasn't spread yet. With sslip.io, try again later or use your own domain |

## Adding a service

1. Copy the `catalog` block in `deploy/compose.yml` and set its command, port and settings.
2. Add its public paths to `deploy/caddy/Caddyfile`. Never add `/internal`. A test fails if
   an endpoint in the API specs has no route, but a new service must be added to that test.
3. Add any new secret to `deploy/dev.env` and update the stored parameter.

The backend image already contains every program in `backend/cmd/`.

## Moving to production

**Don't take real customers on the setup above.** One server holds the only copy of the
database between deploys. These need to be in place first:

- **An SMS provider.** `identity` refuses to start with `APP_ENV=production`, because
  login codes would only go to a log file.
- **Message and call providers.** SMS, WhatsApp and email messages are only recorded, and
  **Call** is off, or dials one fixed number instead of connecting the customer and the rider.
- **A payment gateway.** Online payment uses a built-in test page that takes no money.
  Adding a real one, such as Razorpay or Cashfree, needs new code as well as an account.
- **A payout provider** to send restaurants and riders their money. Bank transfers are simulated today.
- **Real ID and bank checks** for restaurants and riders. Today they are simulated.
- **Photo storage.** Dish photos sit on the server's disk here. Production needs an S3 bucket
  behind CloudFront, set with `MEDIA_S3_BUCKET` and `MEDIA_BASE_URL`; `catalog` refuses to
  start in production without them.
- **A map provider.** The maps use OpenStreetMap's free tiles, which are for development only.
- **Legal text and checks.** The website needs approved terms and a privacy policy. Have a
  lawyer check rider advances, and an accountant the tax on ads and rider pay.
- **Nightly backups and alerts.** Set up the nightly backup and weekly restore check in the
  [backup runbook](runbooks/backup-restore.md). `monitoring/` has ready-made alert rules, but
  the setup above doesn't collect metrics.
- **Your decisions** on a payment gateway, a separate AWS account for production
  (recommended, so a dev mistake can't touch it), and automatic deploys.

The proposed production setup keeps the same Docker image and changes what's around it:

| Part | Dev | Production | USD per month |
|---|---|---|---|
| Services and Kafka | `t3.small` | `t3.medium`, 30 GB disk | 35 |
| Database | container | RDS PostgreSQL 16 `db.t4g.small`, 20 GB, daily backups, restore to any minute | 33 |
| Redis | container | ElastiCache Valkey `cache.t4g.micro` | 12 |
| Entry point | Caddy | Application Load Balancer | 17 plus usage |
| Public IPv4 | 1 | 3 | 11 |
| **Total before tax** | **about 22** | | **about 110** |

A standby database in a second data centre adds about $33. SMS, maps, and
image storage and delivery are extra. RDS supports the
[PostGIS 3.4](https://docs.aws.amazon.com/AmazonRDS/latest/PostgreSQLReleaseNotes/postgresql-extensions.html)
version we develop on.

This part is a proposal, not something you can run yet: `compose.yml` would need
settings for an external database and Redis.
