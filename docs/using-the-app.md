# Using the app

There are four parts, and they work together on one order:

| Part | Who uses it | Where |
|---|---|---|
| Customer app | People ordering food | Android phone |
| Restaurant dashboard | The kitchen | Browser |
| Rider app | Delivery partners | Android phone |
| Admin panel | You | Browser |

**Start it** on your own computer with [demo.md](demo.md), or on a server with
[deploy-aws.md](deploy-aws.md). `demo.md` also has ready-made logins and a 10-minute script
that takes one order through all four parts.

**Still simulated (27 Dec 2026):** login codes appear in a log instead of an SMS, paying
online takes no money, and tracking shows distance and time instead of a map. Groceries
come after food.

## Customer: order food

1. Enter your mobile number, then the 6-digit code. The first time, also give your name and
   date of birth. You must be 18 or older.
2. Allow location to see restaurants near you, or skip it to see the ones around Park
   Street. Search by restaurant name or cuisine, or turn on **Pure veg**.
3. Open a restaurant and tap **Add** on the dishes you want. A cart holds one restaurant at
   a time; the app asks before clearing it.
4. In the cart, type your address, add a note or a tip if you like, and choose **Cash on
   delivery** or **Pay online (test mode)**. The full bill is shown before you order.
5. Tap **Place order**. You can cancel until the restaurant accepts.
6. Watch the order move from the kitchen to your door. When the rider arrives, tell them the
   4-digit code on your screen.

Past orders are under **Your orders**. The app starts in your phone's language: English,
Bengali or Hindi.

## Restaurant: take orders

1. Log in with the email and password you were given. The first time, scan the QR code with
   Google Authenticator and type the code it shows.
2. Tap **Turn on sound** so new orders ring. Do this each time you open the page.
3. When an order arrives, choose the cooking time and tap **Accept**, or tap **Can't take
   it** and give a reason.
4. Tap **Food is ready** when it's packed.
5. When the rider comes, type the 4-digit pickup code from their phone and tap **Hand over**.

If a dish runs out, switch it off under **Menu**. To stop all new orders, switch off
**Taking orders** at the top.

## Rider: deliver

Riders can't sign up in the app; an account is created for them.

1. Log in with the registered number and the 6-digit code.
2. Turn the big switch to go online. Set location to **Allow all the time**, so orders reach
   you with the screen off.
3. An offer shows your pay, both distances and a 30-second countdown. Tap **Accept order**
   or **Skip**.
4. Tap **Navigate** to get to the restaurant, and show the pickup code at the counter.
5. Deliver the food and collect the cash if the screen says so. Type the customer's 4-digit
   code and tap **Mark delivered**.

**See earnings and trips** shows your pay, the cash you're holding, and who owes whom.

## Admin: run the service

Log in like a restaurant does, with an admin account.

- **Orders:** find any order by its code or status, and open it to see the bill, the rider and
  the time of every step.
- **Restaurants:** pause a restaurant, or switch its dishes on and off.
- **Riders** and **All users:** find a person, and disable or re-enable their account.
- **Settings:** change delivery fees, the platform fee, delivery distance and rider pay.
  Changes apply within 30 seconds.

Accounts for admins, restaurants and riders are created with a command. See
[deploy-aws.md, step 6](deploy-aws.md#6-create-the-logins) on a server, or the
[README](../README.md#log-in-identity) on your computer.

## Common problems

| What you see | What to do |
|---|---|
| The login code never arrives | It isn't sent by SMS yet. Run `make otp` on your computer, or read the log on the server |
| "Too many attempts" | Wait. A number can ask for a code every 30 seconds, and 5 times an hour |
| Staff login is locked | After 5 wrong passwords, wait 15 minutes |
| "No restaurants deliver here yet" | The sample restaurants are all in Kolkata. Turn off location for the app to use Park Street |
| The rider gets no offers | The rider must be online and near the restaurant, with no other delivery in progress |
| The restaurant shows as closed | Switch on **Taking orders** in the dashboard, or resume it in the admin panel |
| The restaurant hears nothing | Tap **Turn on sound** again after reloading the page |
