import createClient from "openapi-fetch";

import type { components as CatalogComponents, paths as CatalogPaths } from "./gen/catalog";
import type { components as IdentityComponents, paths as IdentityPaths } from "./gen/identity";
import type { components as OrdersComponents, paths as OrdersPaths } from "./gen/orders";
import type { components as DispatchComponents, paths as DispatchPaths } from "./gen/dispatch";
import type { components as LedgerComponents, paths as LedgerPaths } from "./gen/ledger";
import type { components as NotifyComponents, paths as NotifyPaths } from "./gen/notify";

export type { CatalogPaths, DispatchPaths, IdentityPaths, LedgerPaths, NotifyPaths, OrdersPaths };

type CatalogSchemas = CatalogComponents["schemas"];
type IdentitySchemas = IdentityComponents["schemas"];
type OrdersSchemas = OrdersComponents["schemas"];
type DispatchSchemas = DispatchComponents["schemas"];
type LedgerSchemas = LedgerComponents["schemas"];
type NotifySchemas = NotifyComponents["schemas"];

export type RestaurantSummary = CatalogSchemas["RestaurantSummary"];
export type Restaurant = CatalogSchemas["Restaurant"];
export type RestaurantPage = CatalogSchemas["RestaurantPage"];
export type MenuCategory = CatalogSchemas["MenuCategory"];
export type MenuItem = CatalogSchemas["MenuItem"];
export type Slot = CatalogSchemas["Slot"];
export type Variant = CatalogSchemas["Variant"];
export type Addon = CatalogSchemas["Addon"];
export type AddonGroup = CatalogSchemas["AddonGroup"];
export type ServeWindow = CatalogSchemas["Window"];
export type DietTag = CatalogSchemas["DietTag"];
export type DietFilter = CatalogSchemas["DietFilter"];
export type Allergen = CatalogSchemas["Allergen"];
export type CategoryInput = CatalogSchemas["CategoryInput"];
export type ItemInput = CatalogSchemas["ItemInput"];
export type HomeFeed = CatalogSchemas["HomeFeed"];
export type SearchResult = CatalogSchemas["SearchResult"];
export type DishHit = CatalogSchemas["DishHit"];
export type Favourite = CatalogSchemas["Favourite"];
export type FavouriteList = CatalogSchemas["FavouriteList"];
export type FavouritesPage = CatalogSchemas["FavouritesPage"];
export type Ad = CatalogSchemas["Ad"];
export type AdStatus = CatalogSchemas["AdStatus"];
export type AdRules = CatalogSchemas["AdRules"];
export type AdInput = CatalogSchemas["AdInput"];
export type AdChange = CatalogSchemas["AdChange"];
export type AdCampaign = CatalogSchemas["AdCampaign"];
export type AdResults = CatalogSchemas["AdResults"];
export type AdDayResults = CatalogSchemas["AdDayResults"];
export type MenuVisitDay = CatalogSchemas["MenuVisitDay"];
export type RestaurantAds = CatalogSchemas["RestaurantAds"];
export type AdminAd = CatalogSchemas["AdminAd"];
export type AdminAds = CatalogSchemas["AdminAds"];
export type Banner = CatalogSchemas["Banner"];
export type AdminBanner = CatalogSchemas["AdminBanner"];
export type BannerInput = CatalogSchemas["BannerInput"];
export type CollectionKey = CatalogSchemas["CollectionKey"];
export type OpenState = CatalogSchemas["OpenState"];
export type ZoneInfo = CatalogSchemas["ZoneInfo"];
export type Zone = CatalogSchemas["Zone"];
export type ZoneInput = CatalogSchemas["ZoneInput"];
export type Application = CatalogSchemas["Application"];
export type ApplicationInput = CatalogSchemas["ApplicationInput"];
export type ApplicationSummary = CatalogSchemas["ApplicationSummary"];
export type ApplicationStatus = CatalogSchemas["ApplicationStatus"];
export type ApplicationDocument = CatalogSchemas["ApplicationDocument"];
export type KYCCheck = CatalogSchemas["KYCCheck"];
export type Contract = CatalogSchemas["Contract"];
export type Tokens = IdentitySchemas["Tokens"];
export type User = IdentitySchemas["User"];
export type Role = IdentitySchemas["Role"];
export type Team = IdentitySchemas["Team"];
export type TeamMember = IdentitySchemas["TeamMember"];
export type TeamInvite = IdentitySchemas["TeamInvite"];
export type TeamRole = IdentitySchemas["TeamRole"];
export type TeamRoleName = IdentitySchemas["TeamRoleName"];
export type LoginResult = IdentitySchemas["LoginResult"];
export type Order = OrdersSchemas["Order"];
export type OrderStatus = OrdersSchemas["OrderStatus"];
export type Fulfilment = OrdersSchemas["Fulfilment"];
export type Tracking = OrdersSchemas["Tracking"];
export type Group = OrdersSchemas["Group"];
export type GroupPerson = OrdersSchemas["GroupPerson"];
export type Share = OrdersSchemas["Share"];
export type Quote = OrdersSchemas["Quote"];
export type Bill = OrdersSchemas["Bill"];
export type Cart = OrdersSchemas["Cart"];
export type CartLine = OrdersSchemas["CartLine"];
export type OrderLine = OrdersSchemas["Line"];
export type Ticket = OrdersSchemas["Ticket"];
export type TicketInput = OrdersSchemas["TicketInput"];
export type TicketItem = OrdersSchemas["TicketItem"];
export type TicketIssue = OrdersSchemas["Issue"];
export type OrderHelp = OrdersSchemas["Help"];
export type TicketDecision = OrdersSchemas["Decision"];
export type SupportRules = OrdersSchemas["SupportRules"];
export type Rating = OrdersSchemas["Rating"];
export type RatingInput = OrdersSchemas["RatingInput"];
export type RatingState = OrdersSchemas["RatingState"];
export type RatingSummary = OrdersSchemas["RatingSummary"];
export type RatingRules = OrdersSchemas["RatingRules"];
export type OpsRules = OrdersSchemas["OpsRules"];
export type OpsStatus = OrdersSchemas["OpsStatus"];
export type RestaurantAlert = OrdersSchemas["RestaurantAlert"];
export type Sales = OrdersSchemas["Sales"];
export type SalesDay = OrdersSchemas["SalesDay"];
export type Insights = OrdersSchemas["Insights"];
export type Analytics = OrdersSchemas["Analytics"];
export type AnalyticsDay = OrdersSchemas["AnalyticsDay"];
export type AnalyticsReason = OrdersSchemas["AnalyticsReason"];
export type Cohort = OrdersSchemas["Cohort"];
export type DishSales = OrdersSchemas["DishSales"];
export type Benchmark = OrdersSchemas["Benchmark"];
export type BenchmarkMetric = OrdersSchemas["BenchmarkMetric"];
export type PosSetup = OrdersSchemas["PosSetup"];
export type PosKey = OrdersSchemas["PosKey"];
export type PosDelivery = OrdersSchemas["PosDelivery"];
export type CombinedSales = OrdersSchemas["CombinedSales"];
export type TopDish = OrdersSchemas["TopDish"];
export type PublicReview = OrdersSchemas["PublicReview"];
export type Reviews = OrdersSchemas["Reviews"];
export type RestaurantRatings = OrdersSchemas["RestaurantRatings"];
export type RiderRating = OrdersSchemas["RiderRating"];
export type AfterTip = OrdersSchemas["Tip"];
export type TipResult = OrdersSchemas["TipResult"];
export type RiderHome = DispatchSchemas["RiderHome"];
export type Offer = DispatchSchemas["Offer"];
export type CurrentTrip = DispatchSchemas["CurrentTrip"];
export type Shift = DispatchSchemas["Shift"];
export type Level = DispatchSchemas["Level"];
export type RiderLevel = DispatchSchemas["RiderLevel"];
export type LevelGoal = DispatchSchemas["LevelGoal"];
export type RiderShifts = DispatchSchemas["RiderShifts"];
export type ShiftInput = DispatchSchemas["ShiftInput"];
export type AdminShift = DispatchSchemas["AdminShift"];
export type Boost = DispatchSchemas["Boost"];
export type BoostReason = DispatchSchemas["BoostReason"];
export type TripStop = DispatchSchemas["Stop"];
export type Trip = DispatchSchemas["Trip"];
export type RiderPosition = DispatchSchemas["RiderPosition"];
export type RiderMoney = LedgerSchemas["RiderSummary"];
export type RiskCase = OrdersSchemas["RiskCase"];
export type RiskAccount = OrdersSchemas["RiskAccount"];
export type RiskState = OrdersSchemas["RiskState"];
export type RiskKind = OrdersSchemas["RiskKind"];
export type RiderRisk = DispatchSchemas["RiderRisk"];
export type RiderPay = LedgerSchemas["RiderPay"];
export type RiderPayout = LedgerSchemas["RiderPayout"];
export type AdminRiderPayouts = LedgerSchemas["AdminRiderPayouts"];
export type RiderPayRules = LedgerSchemas["RiderPayRules"];
export type RestaurantMoney = LedgerSchemas["RestaurantSummary"];
export type LedgerBalance = LedgerSchemas["Balance"];
export type LedgerEntryLine = LedgerSchemas["EntryLine"];
export type Payout = LedgerSchemas["Payout"];
export type PayoutStatus = LedgerSchemas["PayoutStatus"];
export type UpcomingPayout = LedgerSchemas["UpcomingPayout"];
export type RestaurantPayouts = LedgerSchemas["RestaurantPayouts"];
export type PayoutRun = LedgerSchemas["PayoutRun"];
export type FinanceSummary = LedgerSchemas["FinanceSummary"];
export type FinanceSettings = LedgerSchemas["FinanceSettings"];
export type PushDevice = NotifySchemas["Device"];
export type NotifyPreferences = NotifySchemas["Preferences"];
export type NotifyPreferencesInput = NotifySchemas["PreferencesInput"];
export type MaskedCall = NotifySchemas["MaskedCall"];
export type ChatMessage = NotifySchemas["ChatMessage"];
export type ChatThread = NotifySchemas["ChatThread"];
export type InboxThread = NotifySchemas["InboxThread"];
export type Campaign = NotifySchemas["Campaign"];
export type CampaignInput = NotifySchemas["CampaignInput"];
export type CampaignText = NotifySchemas["CampaignText"];
export type MessageChannel = NotifySchemas["Channel"];
export type MessageLogEntry = NotifySchemas["LogEntry"];
export type PricingSettings = OrdersSchemas["PricingSettings"];
export type Wallet = OrdersSchemas["Wallet"];
export type WalletTxn = OrdersSchemas["WalletTxn"];
export type Payment = OrdersSchemas["Payment"];
export type Refund = OrdersSchemas["Refund"];
export type ReconRun = OrdersSchemas["ReconRun"];
export type ReconItem = OrdersSchemas["ReconItem"];
export type Safeguards = OrdersSchemas["Safeguards"];
export type RefundUse = OrdersSchemas["RefundUse"];
export type Delays = OrdersSchemas["Delays"];
export type RiderProfile = DispatchSchemas["RiderProfile"];
export type KYCInput = DispatchSchemas["KYCInput"];
export type RiderKYCCheck = DispatchSchemas["KYCCheck"];
export type Vehicle = DispatchSchemas["Vehicle"];
export type AdminRider = DispatchSchemas["AdminRider"];
export type RiderCash = DispatchSchemas["RiderCash"];
export type Deposit = DispatchSchemas["Deposit"];
export type Incentive = DispatchSchemas["Incentive"];
export type IncentiveInput = DispatchSchemas["IncentiveInput"];
export type RiderWeek = DispatchSchemas["RiderWeek"];
export type RiderHelp = DispatchSchemas["RiderHelp"];
export type SOSAlert = DispatchSchemas["SOS"];
export type Unreachable = DispatchSchemas["Unreachable"];
export type RiderRules = DispatchSchemas["RiderRules"];
export type Fault = OrdersSchemas["Fault"];
export type CouponOffer = OrdersSchemas["Offer"];
export type OfferBadge = OrdersSchemas["OfferBadge"];
export type OfferBadges = OrdersSchemas["OfferBadges"];
export type CouponResult = OrdersSchemas["CouponResult"];
export type CouponProblem = OrdersSchemas["CouponProblem"];
export type OfferLimits = OrdersSchemas["OfferLimits"];
export type OwnOffer = OrdersSchemas["OwnOffer"];
export type OwnOffers = OrdersSchemas["OwnOffers"];
export type NewOffer = OrdersSchemas["NewOffer"];
export type CouponKind = OrdersSchemas["CouponKind"];
export type Coupon = OrdersSchemas["Coupon"];
export type MemberPlan = OrdersSchemas["MemberPlan"];
export type AdminMemberPlan = OrdersSchemas["AdminMemberPlan"];
export type MemberPlanInput = OrdersSchemas["MemberPlanInput"];
export type MemberBenefits = OrdersSchemas["MemberBenefits"];
export type MemberPeriod = OrdersSchemas["MemberPeriod"];
export type Membership = OrdersSchemas["Membership"];
export type JoinedMembership = OrdersSchemas["JoinedMembership"];
export type MemberOffer = OrdersSchemas["MemberOffer"];
export type Referral = OrdersSchemas["Referral"];
export type ReferralRules = OrdersSchemas["ReferralRules"];
export type ReferralStatus = OrdersSchemas["ReferralStatus"];
export type ReferralReport = OrdersSchemas["ReferralReport"];
export type RefusedReferral = OrdersSchemas["RefusedReferral"];
export type Party = OrdersSchemas["Party"];
export type PartyStatus = OrdersSchemas["PartyStatus"];
export type PartyTerms = OrdersSchemas["PartyTerms"];
export type PartySettings = OrdersSchemas["PartySettings"];
export type PartyRules = OrdersSchemas["PartyRules"];
export type PartyLine = OrdersSchemas["PartyLine"];
export type PartyRequest = OrdersSchemas["PartyRequest"];
export type GiftCard = OrdersSchemas["GiftCard"];
export type GiftLook = OrdersSchemas["GiftLook"];
export type GiftStatus = OrdersSchemas["GiftStatus"];
export type AdminGiftCard = OrdersSchemas["AdminGiftCard"];
export type CouponInput = OrdersSchemas["CouponInput"];
export type SurgeReason = OrdersSchemas["SurgeReason"];
export type DispatchSettings = DispatchSchemas["DispatchSettings"];
export type AdminUser = IdentitySchemas["AdminUser"];
export type Address = IdentitySchemas["Address"];
export type AddressInput = IdentitySchemas["AddressInput"];
export type AddressCheck = IdentitySchemas["AddressCheck"];
export type Place = IdentitySchemas["Place"];
export type ApiError = CatalogSchemas["ErrorBody"]["error"];

/** Where the app keeps its tokens: SecureStore on mobile, memory + httpOnly cookie on web. */
export interface TokenStore {
  get(): Tokens | null | Promise<Tokens | null>;
  set(tokens: Tokens | null): void | Promise<void>;
}

export interface ApiConfig {
  catalogUrl: string;
  identityUrl: string;
  ordersUrl: string;
  dispatchUrl: string;
  ledgerUrl: string;
  notifyUrl: string;
  tokens: TokenStore;
  /**
   * Replaces the built-in refresh. Web apps keep the refresh token in an
   * httpOnly cookie, so they refresh through their own server route instead.
   */
  refresh?: () => Promise<Tokens | null>;
  /** Called when the refresh token is rejected; the app should show its login screen. */
  onLoggedOut?: () => void;
  fetch?: typeof globalThis.fetch;
  /**
   * The customer app's own id for this phone or browser (random or a hash,
   * never a hardware number). Sent to orders only, where new-customer coupons
   * count per phone (#53).
   */
  device?: () => string | null | Promise<string | null>;
}

/** Paths that must never trigger a refresh-and-retry (they are the refresh). */
const NO_RETRY = ["/v1/auth/"];

/**
 * Builds the typed clients. Every request carries the access token; on a 401
 * the client refreshes once (shared across parallel requests) and retries.
 */
export function createApi(config: ApiConfig) {
  const baseFetch = config.fetch ?? globalThis.fetch.bind(globalThis);
  let refreshing: Promise<Tokens | null> | null = null;

  async function refresh(): Promise<Tokens | null> {
    if (config.refresh) {
      const next = await config.refresh();
      await config.tokens.set(next);
      if (!next) config.onLoggedOut?.();
      return next;
    }
    const current = await config.tokens.get();
    if (!current) return null;
    const res = await baseFetch(`${config.identityUrl}/v1/auth/refresh`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ refresh_token: current.refresh_token }),
    });
    if (!res.ok) {
      await config.tokens.set(null);
      config.onLoggedOut?.();
      return null;
    }
    const body = (await res.json()) as LoginResult;
    const next = body.tokens ?? null;
    await config.tokens.set(next);
    return next;
  }

  const authFetch = async (input: Request): Promise<Response> => {
    if (config.device && input.url.startsWith(config.ordersUrl)) {
      const id = await Promise.resolve(config.device()).catch(() => null);
      if (id) input.headers.set("X-Device-ID", id);
    }
    const retry = input.clone();
    const tokens = await config.tokens.get();
    if (tokens) input.headers.set("Authorization", `Bearer ${tokens.access_token}`);
    const res = await baseFetch(input);

    const path = new URL(input.url).pathname;
    if (res.status !== 401 || !tokens || NO_RETRY.some((p) => path.startsWith(p))) return res;

    refreshing ??= refresh().finally(() => {
      refreshing = null;
    });
    const next = await refreshing;
    if (!next) return res;
    retry.headers.set("Authorization", `Bearer ${next.access_token}`);
    return baseFetch(retry);
  };

  /**
   * Signed-in request for paths the typed clients can't express well, such
   * as file uploads and downloads. Same token handling and refresh.
   */
  const bases = {
    catalog: config.catalogUrl,
    identity: config.identityUrl,
    orders: config.ordersUrl,
  } as const;
  const raw = (service: keyof typeof bases, path: string, init?: RequestInit): Promise<Response> => {
    return authFetch(new Request(bases[service] + path, init));
  };

  return {
    raw,
    catalog: createClient<CatalogPaths>({ baseUrl: config.catalogUrl, fetch: authFetch }),
    identity: createClient<IdentityPaths>({ baseUrl: config.identityUrl, fetch: authFetch }),
    orders: createClient<OrdersPaths>({ baseUrl: config.ordersUrl, fetch: authFetch }),
    dispatch: createClient<DispatchPaths>({ baseUrl: config.dispatchUrl, fetch: authFetch }),
    ledger: createClient<LedgerPaths>({ baseUrl: config.ledgerUrl, fetch: authFetch }),
    notify: createClient<NotifyPaths>({ baseUrl: config.notifyUrl, fetch: authFetch }),
  };
}

export type Api = ReturnType<typeof createApi>;

// Admin operations (#30)
export type StaffRole = IdentitySchemas["StaffRole"];
export type StaffMember = IdentitySchemas["StaffMember"];
export type AuditEvent = IdentitySchemas["AuditEvent"];
export type LiveMap = DispatchSchemas["Live"];
export type LiveRider = DispatchSchemas["LiveRider"];
export type LiveJob = DispatchSchemas["LiveJob"];
export type Incident = CatalogSchemas["Incident"];
// Platform (#31)
export type Flag = CatalogSchemas["Flag"];
export type FlagInput = CatalogSchemas["FlagInput"];
export type FlagGroup = CatalogSchemas["FlagGroup"];
export type Breach = IdentitySchemas["Breach"];
export type BreachInput = IdentitySchemas["BreachInput"];
export type Consent = IdentitySchemas["Consent"];
export type MyData = IdentitySchemas["MyData"];
