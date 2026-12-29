package notify

import "strings"

// Message texts in the three app languages. {code}, {amount} and {text} are
// filled in per message.
type text struct{ Title, Body string }

var templates = map[string]map[string]text{
	"order.accepted": {
		"en": {"Order {code} accepted", "The restaurant is preparing your food."},
		"bn": {"অর্ডার {code} গৃহীত", "রেস্তোরাঁ আপনার খাবার তৈরি করছে।"},
		"hi": {"ऑर्डर {code} स्वीकार हुआ", "रेस्टोरेंट आपका खाना बना रहा है।"},
	},
	"order.picked_up": {
		"en": {"On the way", "Your rider has picked up order {code}."},
		"bn": {"পথে আছে", "আপনার রাইডার অর্ডার {code} নিয়ে রওনা দিয়েছেন।"},
		"hi": {"रास्ते में है", "आपके राइडर ने ऑर्डर {code} उठा लिया है।"},
	},
	"order.delivered": {
		"en": {"Delivered. Enjoy your meal!", "Order {code} was delivered. Tell us how it was in the app."},
		"bn": {"পৌঁছে গেছে। ভালো করে খান!", "অর্ডার {code} পৌঁছে গেছে। অ্যাপে জানান কেমন লাগল।"},
		"hi": {"पहुँच गया। खाने का आनंद लें!", "ऑर्डर {code} पहुँच गया। ऐप में बताएँ कैसा लगा।"},
	},
	"order.ready": {
		"en": {"Your food is ready", "Collect order {code} and show your pickup code at the counter."},
		"bn": {"আপনার খাবার তৈরি", "অর্ডার {code} নিয়ে যান, কাউন্টারে পিকআপ কোডটি দেখান।"},
		"hi": {"आपका खाना तैयार है", "ऑर्डर {code} ले जाएँ और काउंटर पर पिकअप कोड दिखाएँ।"},
	},
	"order.collected": {
		"en": {"Enjoy your meal!", "You collected order {code}. Tell us how it was in the app."},
		"bn": {"ভালো করে খান!", "আপনি অর্ডার {code} নিয়েছেন। অ্যাপে জানান কেমন লাগল।"},
		"hi": {"खाने का आनंद लें!", "आपने ऑर्डर {code} ले लिया। ऐप में बताएँ कैसा लगा।"},
	},
	"order.cancelled": {
		"en": {"Order {code} cancelled", "{text}"},
		"bn": {"অর্ডার {code} বাতিল", "{text}"},
		"hi": {"ऑर्डर {code} रद्द", "{text}"},
	},
	"order.rejected": {
		"en": {"The restaurant couldn't take order {code}", "Sorry about that. {text}"},
		"bn": {"রেস্তোরাঁ অর্ডার {code} নিতে পারেনি", "দুঃখিত। {text}"},
		"hi": {"रेस्टोरेंट ऑर्डर {code} नहीं ले सका", "माफ़ कीजिए। {text}"},
	},
	"ticket.refunded": {
		"en": {"We've refunded you for order {code}", "{text}"},
		"bn": {"অর্ডার {code}-এর জন্য টাকা ফেরত দেওয়া হয়েছে", "{text}"},
		"hi": {"ऑर्डर {code} के लिए पैसे लौटा दिए गए", "{text}"},
	},
	"ticket.closed": {
		"en": {"About your problem with order {code}", "{text}"},
		"bn": {"অর্ডার {code}-এর সমস্যা নিয়ে", "{text}"},
		"hi": {"ऑर्डर {code} की शिकायत के बारे में", "{text}"},
	},
	"refund.wallet": {
		"en": {"", "{amount} is in your wallet now."},
		"bn": {"", "{amount} এখন আপনার ওয়ালেটে।"},
		"hi": {"", "{amount} अब आपके वॉलेट में है।"},
	},
	"refund.source": {
		"en": {"", "{amount} goes back to your original payment in 3-5 working days."},
		"bn": {"", "{amount} ৩-৫ কার্যদিবসে আপনার আগের পেমেন্টে ফেরত যাবে।"},
		"hi": {"", "{amount} 3-5 कार्यदिवस में आपके पिछले भुगतान में वापस जाएगा।"},
	},
	"refund": {
		"en": {"", "{amount} is on its way back to you."},
		"bn": {"", "{amount} আপনাকে ফেরত পাঠানো হচ্ছে।"},
		"hi": {"", "{amount} आपको वापस भेजा जा रहा है।"},
	},
	"no_refund": {
		"en": {"", "Open the app for details."},
		"bn": {"", "বিস্তারিত অ্যাপে দেখুন।"},
		"hi": {"", "जानकारी ऐप में देखें।"},
	},
	"membership.paid": {
		"en": {"Welcome to {name}", "Your membership runs until {date}. Your benefits apply by themselves in the cart."},
		"bn": {"{name}-এ স্বাগতম", "আপনার মেম্বারশিপ {date} পর্যন্ত চলবে। সুবিধাগুলো কার্টে নিজে থেকেই যোগ হবে।"},
		"hi": {"{name} में स्वागत है", "आपकी मेंबरशिप {date} तक चलेगी। फ़ायदे कार्ट में अपने-आप जुड़ जाएँगे।"},
	},
	"membership.refunded": {
		"en": {"{name} cancelled", "{text}"},
		"bn": {"{name} বাতিল হয়েছে", "{text}"},
		"hi": {"{name} रद्द हो गई", "{text}"},
	},
	"membership.ending": {
		"en": {"{name} ends on {date}", "It won't renew by itself. Renew in the app to keep your benefits."},
		"bn": {"{name} {date} তারিখে শেষ হবে", "এটি নিজে থেকে রিনিউ হয় না। সুবিধা চালু রাখতে অ্যাপে রিনিউ করুন।"},
		"hi": {"{name} {date} को खत्म होगी", "यह अपने-आप रिन्यू नहीं होती। फ़ायदे जारी रखने के लिए ऐप में रिन्यू करें।"},
	},
	"referral.joined": {
		"en": {"{amount} added to your wallet", "Your invite reward is here. Use it on your next order."},
		"bn": {"আপনার ওয়ালেটে {amount} যোগ হয়েছে", "এটি আপনার আমন্ত্রণের পুরস্কার। পরের অর্ডারে ব্যবহার করুন।"},
		"hi": {"आपके वॉलेट में {amount} जुड़ गए", "यह आपके न्योते का इनाम है। अगले ऑर्डर पर इस्तेमाल करें।"},
	},
	"referral.invited": {
		"en": {"{amount} added to your wallet", "A friend you invited got their first order. Thank you!"},
		"bn": {"আপনার ওয়ালেটে {amount} যোগ হয়েছে", "আপনার আমন্ত্রিত এক বন্ধু প্রথম অর্ডার পেয়েছেন। ধন্যবাদ!"},
		"hi": {"आपके वॉलेट में {amount} जुड़ गए", "आपके बुलाए एक दोस्त को पहला ऑर्डर मिल गया। धन्यवाद!"},
	},
	"gift_card.paid": {
		"en": {"Your {amount} gift card is ready", "Open the app to send it."},
		"bn": {"আপনার {amount} গিফট কার্ড তৈরি", "পাঠাতে অ্যাপ খুলুন।"},
		"hi": {"आपका {amount} का गिफ़्ट कार्ड तैयार है", "भेजने के लिए ऐप खोलें।"},
	},
	"gift_card.refunded": {
		"en": {"Gift card cancelled", "{text}"},
		"bn": {"গিফট কার্ড বাতিল হয়েছে", "{text}"},
		"hi": {"गिफ़्ट कार्ड रद्द हो गया", "{text}"},
	},
	"gift_card.ending": {
		"en": {"Your {amount} gift card is still unused", "It expires on {date}. Remind the person you gave it to."},
		"bn": {"আপনার {amount} গিফট কার্ড এখনও ব্যবহার হয়নি", "{date} তারিখে মেয়াদ শেষ। যাঁকে দিয়েছেন তাঁকে মনে করিয়ে দিন।"},
		"hi": {"आपका {amount} का गिफ़्ट कार्ड अभी इस्तेमाल नहीं हुआ", "{date} को इसकी वैधता खत्म होगी। जिन्हें दिया है उन्हें याद दिला दें।"},
	},
	"party.quoted": {
		"en": {"{name} sent a price for your party", "The total is {amount}. Accept it by {time}."},
		"bn": {"আপনার পার্টির দাম জানিয়েছে {name}", "মোট {amount}। {time}-এর মধ্যে রাজি হলে জানান।"},
		"hi": {"{name} ने आपकी पार्टी की कीमत भेजी है", "कुल {amount}। {time} तक स्वीकार करें।"},
	},
	"party.declined": {
		"en": {"{name} can't take your party order", "Open the app to see why, or ask another restaurant."},
		"bn": {"{name} আপনার পার্টির অর্ডার নিতে পারছে না", "কারণ দেখতে অ্যাপ খুলুন, বা অন্য রেস্তোরাঁকে বলুন।"},
		"hi": {"{name} आपकी पार्टी का ऑर्डर नहीं ले सकता", "वजह देखने के लिए ऐप खोलें, या किसी और रेस्टोरेंट से पूछें।"},
	},
	"party.unanswered": {
		"en": {"{name} didn't answer in time", "Please ask another restaurant for your party."},
		"bn": {"{name} সময়মতো উত্তর দেয়নি", "আপনার পার্টির জন্য অন্য রেস্তোরাঁকে বলুন।"},
		"hi": {"{name} ने समय पर जवाब नहीं दिया", "अपनी पार्टी के लिए किसी और रेस्टोरेंट से पूछें।"},
	},
	"party.deposit": {
		"en": {"Your party is booked", "{name} has your order {code} for {time}."},
		"bn": {"আপনার পার্টির বুকিং হয়ে গেছে", "{time}-এর জন্য {name} আপনার অর্ডার {code} পেয়েছে।"},
		"hi": {"आपकी पार्टी बुक हो गई", "{name} को {time} के लिए आपका ऑर्डर {code} मिल गया है।"},
	},
	"party.balance": {
		"en": {"Party order {code} is fully paid", "{name} has everything it needs for {time}."},
		"bn": {"পার্টির অর্ডার {code}-এর পুরো টাকা দেওয়া হয়েছে", "{time}-এর জন্য {name} তৈরি।"},
		"hi": {"पार्टी ऑर्डर {code} का पूरा भुगतान हो गया", "{time} के लिए {name} तैयार है।"},
	},
	"party.due": {
		"en": {"Pay {amount} for your party", "Pay by {time}, or the booking is cancelled and the deposit is kept."},
		"bn": {"পার্টির বাকি {amount} দিন", "{time}-এর মধ্যে দিন, না হলে বুকিং বাতিল হবে এবং অগ্রিম ফেরত পাবেন না।"},
		"hi": {"अपनी पार्टी के लिए {amount} चुकाएँ", "{time} तक चुकाएँ, वरना बुकिंग रद्द होगी और एडवांस वापस नहीं मिलेगा।"},
	},
	"party.cancelled": {
		"en": {"Party order {code} is cancelled", "{text} Open the app to see why."},
		"bn": {"পার্টির অর্ডার {code} বাতিল হয়েছে", "{text} কারণ দেখতে অ্যাপ খুলুন।"},
		"hi": {"पार्टी ऑर्डर {code} रद्द हो गया", "{text} वजह देखने के लिए ऐप खोलें।"},
	},
	"party.cooking": {
		"en": {"Your party food is being cooked", "Follow order {code} in the app."},
		"bn": {"আপনার পার্টির খাবার রান্না হচ্ছে", "অ্যাপে অর্ডার {code} দেখুন।"},
		"hi": {"आपकी पार्टी का खाना बन रहा है", "ऐप में ऑर्डर {code} देखें।"},
	},
	"tip.received": {
		"en": {"You got a {amount} tip", "The customer of order {code} added a tip. It's in your earnings."},
		"bn": {"আপনি {amount} টিপ পেয়েছেন", "অর্ডার {code}-এর গ্রাহক টিপ দিয়েছেন। এটা আপনার আয়ে যোগ হয়েছে।"},
		"hi": {"आपको {amount} टिप मिली", "ऑर्डर {code} के ग्राहक ने टिप दी। यह आपकी कमाई में जुड़ गई।"},
	},
	"level.up": {
		"en": {"You're now {level}", "Your last four weeks earned it. See what {level} gives you in the app."},
		"bn": {"আপনি এখন {level}", "গত চার সপ্তাহের কাজে এটি পেয়েছেন। {level} হলে কী পাবেন তা অ্যাপে দেখুন।"},
		"hi": {"अब आप {level} हैं", "यह आपके पिछले चार हफ्तों के काम से मिला है। {level} पर क्या मिलता है, ऐप में देखें।"},
	},
	"level.down": {
		"en": {"Your level is {level} this week", "Open the app to see which numbers changed and how to move up again."},
		"bn": {"এই সপ্তাহে আপনার লেভেল {level}", "কোন সংখ্যা বদলেছে এবং কীভাবে আবার উপরে উঠবেন, অ্যাপে দেখুন।"},
		"hi": {"इस हफ्ते आपका लेवल {level} है", "ऐप में देखें कौन से आँकड़े बदले और फिर ऊपर कैसे जाएँ।"},
	},
	"shift.soon": {
		"en": {"Your shift starts at {from}", "Go online by {from} and stay online until {to}."},
		"bn": {"আপনার শিফট শুরু {from}-এ", "{from}-এর মধ্যে অনলাইন হন এবং {to} পর্যন্ত অনলাইন থাকুন।"},
		"hi": {"आपकी शिफ्ट {from} बजे शुरू है", "{from} बजे तक ऑनलाइन हों और {to} बजे तक ऑनलाइन रहें।"},
	},
	"shift.cancelled": {
		"en": {"Your shift was called off", "The shift on {date}, {from} to {to}, won't run. You can book another one in the app."},
		"bn": {"আপনার শিফট বাতিল হয়েছে", "{date} তারিখের {from} থেকে {to} শিফটটি হবে না। অ্যাপে অন্য শিফট বুক করতে পারেন।"},
		"hi": {"आपकी शिफ्ट रद्द हो गई", "{date} की {from} से {to} की शिफ्ट नहीं होगी। ऐप में दूसरी शिफ्ट बुक करें।"},
	},
	"offer.new": {
		"en": {"New delivery request", "Open the app to accept it before it goes to someone else."},
		"bn": {"নতুন ডেলিভারির অনুরোধ", "অন্য কেউ নেওয়ার আগে অ্যাপ খুলে গ্রহণ করুন।"},
		"hi": {"नई डिलीवरी का अनुरोध", "किसी और के लेने से पहले ऐप खोलकर स्वीकार करें।"},
	},
	"chat.from_rider": {
		"en": {"Message from your rider", "{text}"},
		"bn": {"আপনার রাইডারের বার্তা", "{text}"},
		"hi": {"आपके राइडर का संदेश", "{text}"},
	},
	"chat.from_customer": {
		"en": {"Message from the customer", "{text}"},
		"bn": {"গ্রাহকের বার্তা", "{text}"},
		"hi": {"ग्राहक का संदेश", "{text}"},
	},
	"chat.from_support": {
		"en": {"Reply from support", "{text}"},
		"bn": {"সাপোর্টের উত্তর", "{text}"},
		"hi": {"सपोर्ट का जवाब", "{text}"},
	},
	"unsubscribe": {
		"en": {"", "Stop these messages: {text}"},
		"bn": {"", "এই বার্তা বন্ধ করুন: {text}"},
		"hi": {"", "ये संदेश बंद करें: {text}"},
	},
}

// render fills a template for a locale (English when missing).
func render(key, locale string, vars map[string]string) text {
	byLocale := templates[key]
	t, ok := byLocale[locale]
	if !ok {
		t = byLocale["en"]
	}
	for k, v := range vars {
		t.Title = strings.ReplaceAll(t.Title, "{"+k+"}", v)
		t.Body = strings.ReplaceAll(t.Body, "{"+k+"}", v)
	}
	return t
}

// rupees formats paise as ₹1,234.50 (₹1,234 when whole).
func rupees(paise int64) string {
	whole, frac := paise/100, paise%100
	s := []byte{}
	digits := []byte(itoa(whole))
	for i, d := range digits {
		left := len(digits) - i
		if i > 0 && left >= 3 && (left == 3 || (left > 3 && (left-3)%2 == 0)) {
			s = append(s, ',')
		}
		s = append(s, d)
	}
	out := "₹" + string(s)
	if frac != 0 {
		out += "." + string([]byte{byte('0' + frac/10), byte('0' + frac%10)})
	}
	return out
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
