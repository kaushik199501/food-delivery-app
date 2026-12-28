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

**Still simulated (28 Dec 2026):**

- Login codes appear in a log instead of an SMS.
- Notifications, SMS, WhatsApp and email are recorded under **Messages** in the admin panel, not
  sent. **Call** is off unless a test number is set. Chat is real.
- Paying online takes no money, and payouts to restaurants don't reach a bank.
- ID and bank checks for restaurants and riders are not real.
- Tracking shows distance and time instead of a map.

Groceries come after food.

## Customer: order food

1. Enter your mobile number, then the 6-digit code. The first time, also give your name and
   date of birth. You must be 18 or older.
2. Allow location to see restaurants near you, or skip it to see the ones around Park
   Street. Search for a dish or restaurant (spelling doesn't have to be exact), or use the
   filters, such as **Pure veg** and **Offers**.
3. Open a restaurant and tap **Add** on the dishes you want. Some ask for a size or extras. A cart holds one restaurant at
   a time; the app asks before clearing it.
4. In the cart, choose a saved address, or add one by placing the pin on your door. The app
   warns you if something looks wrong, such as a missing flat number. Apply a coupon, add a
   note or a tip if you like, and choose how to pay: online, cash, or your wallet if it covers
   the bill. The full bill is shown before you order.
5. Place the order. If you pay online and it fails, no money is taken, and you have 15 minutes
   to try again or switch to cash. You can cancel until just after the restaurant accepts;
   the app counts down the time left. Choose whether a refund goes to your wallet or back to
   how you paid.
6. Watch the order move from the kitchen to your door. When the rider arrives, tell them the
   4-digit code on your screen.

Once a rider is assigned, tap **Chat** or **Call** to reach them. Your numbers stay hidden from each
other.
**If something was wrong with the food,** open the order and tap **Get help with this order**. Say
what happened, pick the dishes, and add a photo if it asks. Small refunds are instant. For the
rest, a person replies, and the answer appears on the same screen.

**After it arrives,** tap **Rate this order** to give stars for the food and the delivery, write a
review, and tip the rider. Your name isn't shown with the review.

For anything else, **Chat with support** is under **Your orders**.

You get updates about your orders. Offers are off until you switch them on under
**Notifications**, and you can stop them there at any time.

**Your data and privacy,** also under **Your orders**, is where you download everything we hold about
you, or delete your account.

Past orders are under **Your orders**, where **Order again** repeats one at today's prices. The app starts in your phone's language: English,
Bengali or Hindi.

## Restaurant: sign up

1. On the dashboard's login page, choose **List your restaurant** and create a login. You must
   be 18 or older.
2. Log in, and fill in the 5 steps: restaurant and map pin, FSSAI and PAN, bank, documents,
   and agreement. Your answers are saved as you go.
3. Wait for approval. If something needs fixing, the page says what.
4. Once approved, choose **Open my dashboard**.

## Restaurant: take orders

1. Log in with your email and password. The first time, scan the QR code with
   Google Authenticator and type the code it shows.
2. Tap **Turn on sound** so new orders ring. Do this each time you open the page.
3. When an order arrives, choose the cooking time and tap **Accept**, or tap **Can't take
   it** and give a reason.
4. Tap **Food is ready** when it's packed.
5. When the rider comes, type the 4-digit pickup code from their phone and tap **Hand over**.

- **A dish runs out:** switch it off under **Menu**. Owners can also add sections and dishes
  there, with sizes, add-ons, allergens, serving times and a photo.
- **Opening times:** set them under **Hours**. Customers can't order outside them.
- **The kitchen is rushed:** set **Kitchen speed** to busy, so customers see a longer time.
- **Stop all new orders:** switch off **Taking orders** at the top.

**Complaints** shows what customers reported and what comes off your next payout. For each one that
needs your answer, tap **Accept**, or **Dispute** with your reason and the support team decides.

**Answer every order.** One that nobody accepts within 8 minutes is cancelled and refunded. After 3
misses in a day the restaurant is paused, until you switch **Taking orders** back on.

**Reviews** shows your ratings. Tap **Reply** to answer a review; everyone can read the reply.

Owners can see sales, busy hours and best sellers under **Sales**, and their weekly payout under **Payouts**, with the commission invoice and the list
of orders behind it.

## Rider: deliver

Riders can't sign up in the app; an account is created for them.

1. Log in with the registered number and the 6-digit code. The first time, fill in **Your
   documents** and pick your zone. You can go online once they're verified.
2. Turn the big switch to go online. Set location to **Allow all the time**, so orders reach
   you with the screen off.
3. An offer shows your pay, both distances and a 30-second countdown. Tap **Accept order**
   or **Skip**.
4. Tap **Navigate** to get to the restaurant, and show the pickup code at the counter.
5. Deliver the food and collect the cash if the screen says so. Type the customer's 4-digit
   code and tap **Mark delivered**.

On the way, **Chat with customer** or **Call customer** if you can't find the door. You don't see
each other's numbers. To reach the team, open **Insurance and help** and tap **Chat with support**.

If nobody comes to the door, tap **Customer not answering** and follow the steps. You are still
paid for the trip.

**See earnings and trips** shows your pay by week, tips, your rating, the cash you're holding, and who
owes whom. The whole tip is yours.
When your cash reaches the limit, deposit it at the hub or by UPI to get cash orders again.

**In an emergency,** hold the red **SOS** button for one second. The team sees where you are.
Someone must be watching the admin panel for this to work.

## Admin: run the service

Log in like a restaurant does, with an admin account. Admins see everything; other staff see only
the pages their role covers.

- **Live map:** see riders online and deliveries under way.
- **Orders:** find any order by its code or status, and open it to see the bill, the rider and
  the time of every step. You can cancel it there, and see who pays before you confirm. Use
  **Refund…** after delivery, or **Give to another rider…** before the food is picked up.
- **Restaurants:** pause a restaurant, or switch its dishes on and off.
- **Restaurant alerts:** call kitchens that didn't answer their orders, then tap **Handled**.
- **Sign-ups:** check a new restaurant's details and documents, then approve it, ask for
  changes, or reject it with a reason.
- **Delivery zones:** draw where you deliver on a map. Pause a zone or mark it slower,
  with a reason such as heavy rain that customers see. A slower zone can also charge a small extra fee.
- **Riders:** see each rider's documents, zone and cash, record a deposit, set up bonuses, and
  answer **SOS** alerts.
- **All users:** find a person, and disable or re-enable their account.
- **Staff:** choose **Add a colleague**, tick the areas they work on, and send them the one-time
  password it shows.
- **Audit log:** see who changed what, including attempts that were refused.
- **Feature flags:** switch a feature on or off, for everyone or only some people or zones.
- **Breach log:** write down a data leak as soon as it's found. It counts down the 72 hours you
  have to report it to the Data Protection Board.
- **Home banners** and **Coupons:** choose what customers see first, and create offers paid for
  by you or by a restaurant.
- **Payments:** see every payment and refund, and a daily check against the payment gateway.
- **Support desk:** decide the complaints that need a person, and refund all, part or none of the
  order. Settle restaurants' disputes with **Give the charge back** or **Keep the charge**.
- **Reviews:** publish or hide reviews that were held back, for example for a phone number or rude
  words.
- **Messages:** answer support chats from customers and riders, and tap **Mark done** when
  finished. Send an offer to the people who switched offers on, and see every message in the log.
- **Finance:** restaurant payouts are made every Monday at 6 am for the week before. Check them,
  send them, and download invoices and tax reports for your accountant.
- **Settings:** change fees, delivery distance, rider pay, and the rules for complaints, ratings
  and tips. Switch on a surge fee when it's busy. Changes apply within 30 seconds.

The first admin, riders and extra restaurant staff are created with a command. See
[deploy-aws.md, step 6](deploy-aws.md#6-create-the-logins) on a server, or the
[README](../README.md#log-in-identity) on your computer.

## Common problems

| What you see | What to do |
|---|---|
| The login code never arrives | It isn't sent by SMS yet. Run `make otp` on your computer, or read the log on the server |
| "Too many attempts" | Wait. A number can ask for a code every 30 seconds, and 5 times an hour |
| Staff login is locked | After 5 wrong passwords, wait 15 minutes |
| "No restaurants deliver here yet" | The samples cover Kolkata only. Turn off location for the app to use Park Street, or check that the delivery zone isn't paused |
| The rider gets no offers | The rider must be online and near the restaurant, with no other delivery in progress. At the cash limit, they get no cash orders |
| The restaurant shows as closed | Check its **Hours**. It may also have been paused for missing orders. Switch on **Taking orders** in the dashboard, or resume it in the admin panel |
| The restaurant hears nothing | Tap **Turn on sound** again after reloading the page |
