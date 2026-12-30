# Changelog

What each release changed for you, newest first. Each line is a commit's summary, linked to its full description and diff. Releases before 2.3.1 are described by their release commits.

## 3.10.0 - 2026-12-30

### Features

- Take the published spec of 2026-12-29: new words for a low ISP proxy confidence ([`abd71c7`](https://github.com/internetdata/sdk-go/commit/abd71c71fb089d4625561752fd9ecc727a209631))
- Add database delivery calls: send each new build to a webhook or your storage ([`f3e60b9`](https://github.com/internetdata/sdk-go/commit/f3e60b9860de6b17d0552afb4d519f0487b7c808))
- Add usage calls: request counts, top values and usage alerts ([`be86f39`](https://github.com/internetdata/sdk-go/commit/be86f396296ae956d0d29952f7f8b393d21548bc))
- Add API key calls: make a narrower key, and rotate or revoke the one in use ([`9b37287`](https://github.com/internetdata/sdk-go/commit/9b37287fa12e8c8f706c5881af3d1c9219174182))
- Add the plans call: the plans on sale, each price with a link to pay ([`d768efe`](https://github.com/internetdata/sdk-go/commit/d768efec26ad83edf558884d735235dd1e049205))

### Fixes

- Middleware: recognize more crawlers ([`ad50d45`](https://github.com/internetdata/sdk-go/commit/ad50d456c107140be3b9b1220703cb140312a14e))
- Middleware: hide a base URL holding %40 when options are printed ([`aada918`](https://github.com/internetdata/sdk-go/commit/aada91843624e79f9e8d44a8b7a60d4e4d3c552a))
- Do not follow a redirect that would turn a write into a read ([`8048706`](https://github.com/internetdata/sdk-go/commit/804870650603203c59cbbbc9791a80272299c116))

## 3.9.0 - 2026-12-29

### Fixes

- Middleware: recognize three more crawlers ([`63d3386`](https://github.com/internetdata/sdk-go/commit/63d3386edcc2f11f3ac1fc2ac8c7b769f79fa131))
- Middleware: look up an address a proxy wrote with its port ([`4aecfea`](https://github.com/internetdata/sdk-go/commit/4aecfeaff8f4fedb6f09f13bc562ca802d3df363))
- Middleware: hide the API key when its options are printed ([`16fe637`](https://github.com/internetdata/sdk-go/commit/16fe6372695902b52fc26dd4c8ce2867899b5c31))

## 3.8.0 - 2026-12-28

### Features

- Take API spec 2026.12.27.2: how a proxy address matched ([`e1c2b18`](https://github.com/internetdata/sdk-go/commit/e1c2b18384e700cd0b7c6c6720882cb2fd471538))

### Fixes

- Middleware: recognize five more crawlers ([`c2dcee9`](https://github.com/internetdata/sdk-go/commit/c2dcee9cb81fe6864b5aac86683a7b9dbc41f503))
- Keep over-long batch lines from failing the addresses sent with them ([`d391275`](https://github.com/internetdata/sdk-go/commit/d3912754146c7c88c3ca6f07cd64199395175430))
- Send the API key to no other origin on a redirect ([`70a40a4`](https://github.com/internetdata/sdk-go/commit/70a40a45670c67202d074b7a29b110f2ee242a70))
- Refuse a base URL with an @ after its host ([`51c74b0`](https://github.com/internetdata/sdk-go/commit/51c74b085f5f4de1f8c4ee883980ca1da0be1a26))
- Keep a base URL's login off the sign-in host ([`a597ec4`](https://github.com/internetdata/sdk-go/commit/a597ec43c26a1eaec55327ee4bab9fe67509f52b))
- Hand back a download link only when it is a whole URL ([`af6d988`](https://github.com/internetdata/sdk-go/commit/af6d988442d936074c76dfd8b3378e085779be11))
- Send no token or code to another origin on a redirect ([`02a7a4d`](https://github.com/internetdata/sdk-go/commit/02a7a4dc320e3f24669f8a274e91b2d2d8c1318a))

## 3.7.1 - 2026-12-27

### Fixes

- Middleware: read four more crawlers' names ([`495dc84`](https://github.com/internetdata/sdk-go/commit/495dc84c3f1873a2ab76a3d11e3aefaf45a9339b))
- Middleware: log nothing for a 404 to a zoned address ([`94e516a`](https://github.com/internetdata/sdk-go/commit/94e516aa24a1369358ad0bb879bcf3a9c0056559))
- Hide an @ in the base URL's path from errors and printed clients ([`88d9b4b`](https://github.com/internetdata/sdk-go/commit/88d9b4b89fda675dd4839369fe378303783ddf0c))

## 3.7.0 - 2026-12-26

### Features

- Take API spec 2026.12.25: a place's region and how exact its point is ([`4ed077b`](https://github.com/internetdata/sdk-go/commit/4ed077b2f09650724f7a3bcd63be7895bd0a1eba))
- Middleware: say when a crawler's agent was withheld from the lookup ([`204c5d7`](https://github.com/internetdata/sdk-go/commit/204c5d7e0a7b1c9e58d3b712d68c7af6a1e51fde))
- Middleware: log a lookup answered with a 404, the sign of a wrong base URL ([`8c75f4c`](https://github.com/internetdata/sdk-go/commit/8c75f4ce32d728cd65f3fdd9ac0e7c62f0593109))

### Fixes

- Refuse a lookup answer that holds a null member ([`f4bd04e`](https://github.com/internetdata/sdk-go/commit/f4bd04e0026f45d8e192d77b211710b14d6f794a))
- Refuse text that is no IP address without repeating it ([`9a09223`](https://github.com/internetdata/sdk-go/commit/9a092231ced1eeedd1d5fd40cdce293c763ad070))
- Keep a base URL's login out of errors, printed clients and sign-in links ([`705c05a`](https://github.com/internetdata/sdk-go/commit/705c05a593f54726a7950192f458bc458f839dc8))
- Keep a download link out of the error when its redirect cannot be read ([`3f13362`](https://github.com/internetdata/sdk-go/commit/3f133628596301166f27276373b0b40cb4eb4a5b))
- Middleware: recognize eight more crawlers ([`c4f6467`](https://github.com/internetdata/sdk-go/commit/c4f6467cc0d01ff30d36abf20860b3baabc5a73d))
- Middleware: recognize seven more crawlers ([`6dd0668`](https://github.com/internetdata/sdk-go/commit/6dd0668369e821655b247b0f8b53213f31668ca3))

## 3.6.0 - 2026-12-24

### Features

- Middleware: log a failed lookup and a missing API key ([`3b05bfd`](https://github.com/internetdata/sdk-go/commit/3b05bfddba3d07d4017e8ed5ab94bd5261a6da72))

### Fixes

- Keep a link a transport quotes out of the error too ([`ce3c03a`](https://github.com/internetdata/sdk-go/commit/ce3c03a609a366066b03c2a515f0e8553099f7a4))
- Send no queued chunk for addresses nobody awaits ([`bced4a3`](https://github.com/internetdata/sdk-go/commit/bced4a36405c826066668e561795a6d4752f3a80))
- Keep a download link out of a failed download's error ([`61df2fb`](https://github.com/internetdata/sdk-go/commit/61df2fb8c5e230939c97cd6b7c702df818906b69))
- Read a Retry-After of 0, or a date already past, as a rate limit ([`5e7b77b`](https://github.com/internetdata/sdk-go/commit/5e7b77b6488c3fad2159839f4145a17c744e0b4c))
- DownloadBytes holds a file of a known size once ([`87094b2`](https://github.com/internetdata/sdk-go/commit/87094b2a8c9184cfc003749155ed9c2da102ebe2))
- Give up a shared request waiting out a Retry-After once no caller awaits it ([`c2025dd`](https://github.com/internetdata/sdk-go/commit/c2025dd362fb64778c686b0e0eb0559fcedeba0f))
- Middleware: send at most the first 1,024 bytes of a long User-Agent ([`2f0ea57`](https://github.com/internetdata/sdk-go/commit/2f0ea5753cdd33a3496036ba8143238f046accc6))
- Middleware: AllowBots sends the User-Agent of 8 more named crawlers ([`0f15269`](https://github.com/internetdata/sdk-go/commit/0f1526920507ac1c5a526c15947aca8550444403))

## 3.5.2 - 2026-12-23

### Fixes

- Middleware: refuse a list holding a condition that constrains nothing ([`7efa95a`](https://github.com/internetdata/sdk-go/commit/7efa95a7f5c914ba8148d72c9bd5dc5d1445f41f))
- Middleware: read a list of terms as any-of, refuse a term no answer can match ([`ef55dc1`](https://github.com/internetdata/sdk-go/commit/ef55dc1c86390478fd352b4435a1d8a410649f1c))
- Middleware: allowBots remembers only a public address ([`a4e20a3`](https://github.com/internetdata/sdk-go/commit/a4e20a3b2e8162cff3244b2407adb413369c30bb))
- Middleware: name a non-public client address without its zone ([`4e1d026`](https://github.com/internetdata/sdk-go/commit/4e1d026c8b9b975000f785ffafc600fa97063af2))
- Middleware: warn of a non-public client address once, whatever the address ([`824627d`](https://github.com/internetdata/sdk-go/commit/824627d42523b9974ce8babb435fa7cc5915c048))
- Lookup: refuse a non-address in the words every InternetData library uses ([`f017b52`](https://github.com/internetdata/sdk-go/commit/f017b52afd38720541ed2a11b4e6ef8d586838b9))
- Cache: one entry for every spelling of an IPv6 address ([`c1656d5`](https://github.com/internetdata/sdk-go/commit/c1656d524a0b4abd5b66289bafbc81f391dd6a49))
- Judge a zoned IPv6 address without its zone ([`b452e17`](https://github.com/internetdata/sdk-go/commit/b452e17e70d0715fd2f20c3d5e65c101a482bb16))
- Spec 2026.12.22.2: a spent quota, and is_tor as any Tor node ([`e515169`](https://github.com/internetdata/sdk-go/commit/e515169e2446091cbb45674cc0f847a662c5965b))
- Middleware: AllowBots sends the User-Agent of 14 more named crawlers ([`ff9a0ed`](https://github.com/internetdata/sdk-go/commit/ff9a0ed431aa0f936b19110a5602efcbc358fc07))
- Spec 2026.12.22: the 429 for spent keyless lookups, and how sure a confidence is ([`cf42d87`](https://github.com/internetdata/sdk-go/commit/cf42d87b2eb2c075f296ca489a489bb45f44ff48))
- Middleware: AllowBots sends the User-Agent of Klaviyo's crawler ([`1713760`](https://github.com/internetdata/sdk-go/commit/1713760562bb8716082d17ab7a594e4baefd5ee2))

## 3.5.1 - 2026-12-21

### Fixes

- Middleware: a NaN bound is refused when built ([`55fd39a`](https://github.com/internetdata/sdk-go/commit/55fd39a004e50c5d48bdd2743b7139d869df4e63))
- Test corpus: six more crawler terms ([`5030db6`](https://github.com/internetdata/sdk-go/commit/5030db6c5d5853ae32e6e52be1bbbe944ecb7b88))
- Middleware: allowBots sends the User-Agent of 6 more named crawlers ([`201f19e`](https://github.com/internetdata/sdk-go/commit/201f19ebd9c71dcd70349e167dca8f29c194c54b))
- Test corpus: six more crawler terms ([`3c18a06`](https://github.com/internetdata/sdk-go/commit/3c18a06aeb3ebfd80eee32fdf6a4355a02052e1f))
- Middleware: allowBots sends the User-Agent of 6 more named crawlers ([`2ae9997`](https://github.com/internetdata/sdk-go/commit/2ae99972c21af1e2795fbf0466a78cd0ff1b4bfc))
- Re-pin the spec to 2026.12.19: other_origins items are int64 ([`200aa61`](https://github.com/internetdata/sdk-go/commit/200aa6115e8b1918e352b66f5bb18d728d47f21a))
- Test corpus: seven more crawler terms ([`ecd16bd`](https://github.com/internetdata/sdk-go/commit/ecd16bd41be3c3f4c1279cc850829dfa79fcf3f1))
- Middleware: allowBots sends the User-Agent of 7 more named crawlers ([`d3456ed`](https://github.com/internetdata/sdk-go/commit/d3456edcb4f2510dcccf599abf22b477ebabe161))
- Test corpus: two more crawler terms, and seven agents that are no crawler ([`c480f91`](https://github.com/internetdata/sdk-go/commit/c480f91cbea8723597169cb8dad5a1b28021fc8a))
- Middleware: allowBots sends the User-Agent of 2 more named crawlers ([`f4b435d`](https://github.com/internetdata/sdk-go/commit/f4b435d238afcfe1f8fedf97c66ac36119e7b2da))
- Test corpus: a bogon's is_place and place, and four more crawler terms ([`f8cb477`](https://github.com/internetdata/sdk-go/commit/f8cb4776b572561b3e98c6696101964c78d4aca6))
- Middleware: allowBots sends the User-Agent of 4 more named crawlers ([`2e614c3`](https://github.com/internetdata/sdk-go/commit/2e614c37240f43f5a620747c225907bbeb5e7782))

## 3.5.0 - 2026-12-16

### Features

- Read IP Place: IsPlace and Place, its point nil where unknown ([`7475c04`](https://github.com/internetdata/sdk-go/commit/7475c0405dd257dd3a8be6e34674afc0010d35b1))
- Middleware: allowBots sends the User-Agent of 2 more named crawlers ([`1af0b5f`](https://github.com/internetdata/sdk-go/commit/1af0b5f42be1559d9850fde1d5c91aa8d863abb6))
- Middleware: allowBots sends the User-Agent of 5 more named crawlers ([`c56f54e`](https://github.com/internetdata/sdk-go/commit/c56f54eed968701a78fd22b56a40ddfa297279ea))
- Middleware: allowBots sends the User-Agent of 4 more named crawlers ([`d9eb73d`](https://github.com/internetdata/sdk-go/commit/d9eb73d2d5ed41f32809e488ed725128dd1e2d28))
- Middleware: allowBots sends the User-Agent of 7 more named crawlers ([`c7203c3`](https://github.com/internetdata/sdk-go/commit/c7203c39ebb6a4e9d0ca204882b15daa36054be6))

### Fixes

- Capped answer: the message says the organization's quota is used up ([`2a164bd`](https://github.com/internetdata/sdk-go/commit/2a164bd896fefc6c7c0c46e8f979c64489282c5f))
- Test corpus: IP Place, the capped wording and new crawler terms ([`d5937a0`](https://github.com/internetdata/sdk-go/commit/d5937a0853734a78db2cc97574ed64509f15a944))
- Spec 2026.12.16: IP Place's is_place and place ([`605ef73`](https://github.com/internetdata/sdk-go/commit/605ef7340280f457c6fffdf61479c56afec9d672))
- Spec 2026.12.14.2: what a paid plan answers, with no plan named ([`a1779f9`](https://github.com/internetdata/sdk-go/commit/a1779f90138fda8d8a18da408930aa7c1e7d4436))
- Spec 2026.12.14: an ISP proxy's medium confidence, reworded ([`1fbd2f2`](https://github.com/internetdata/sdk-go/commit/1fbd2f26feb58d69116d1ba14451d27d9d3e9195))
- Spec 2026.12.12.2: two response examples follow what the API answers ([`a1d216c`](https://github.com/internetdata/sdk-go/commit/a1d216c2a99a4b297ab3938776eb8e3ffea736e5))

## 3.4.0 - 2026-12-11

### Features

- Middleware: allowBots sends the User-Agent of 5 more named crawlers ([`862c7a0`](https://github.com/internetdata/sdk-go/commit/862c7a070b86192d68ad1f1b7248cd3165ca40a3))
- Five more crawler terms, and five more OAuth host test vectors ([`98b1966`](https://github.com/internetdata/sdk-go/commit/98b1966559e68165cecff62f184e5e90ff41b46f))
- Middleware: allowBots sends the User-Agent of 9 more named crawlers ([`4543246`](https://github.com/internetdata/sdk-go/commit/4543246e85253d3ec5ff3b685562bd6d9f111f5a))
- Read the domains an organization's IP ranges are listed under: ip_ranges.domains and a range's domain ([`6476753`](https://github.com/internetdata/sdk-go/commit/647675318cf01803b8afb8bd7973fe79e66e05ae))

## 3.3.1 - 2026-12-08

### Fixes

- Middleware: allowBots sends the User-Agent of 36 more named crawlers ([`0027aa5`](https://github.com/internetdata/sdk-go/commit/0027aa588c00d5e6fe61038b54eb671490d3b743))

## 3.3.0 - 2026-12-07

### Fixes

- Middleware: log a spent quota (429 quota_exceeded) once a minute ([`bd44d91`](https://github.com/internetdata/sdk-go/commit/bd44d91e0f179e1d3ada5c9ed2ff045e0f33145f))

## 3.2.1 - 2026-12-06

### Fixes

- Spec 2026.12.06: is_pubproxy names its 90-day window; the database list and downloads document a 503 ([`21509bc`](https://github.com/internetdata/sdk-go/commit/21509bc56c05e514cb8165ee3372a6e60f94ef72))
- Refuse an OAuth answer whose list holds a null entry, which read as an empty string ([`aca16bc`](https://github.com/internetdata/sdk-go/commit/aca16bc0aac412b7b0da72f2d17618fdbbd6ef56))
- Middleware: a Bound with no bound set constrains nothing, so New refuses a condition made of one ([`afbbaff`](https://github.com/internetdata/sdk-go/commit/afbbaffda286974e207d19d990f8642eee47821e))

## 3.2.0 - 2026-12-05

### Features

- Read whether an address is an ISP proxy: IsIspproxy and Ispproxy ([`5fc9cfa`](https://github.com/internetdata/sdk-go/commit/5fc9cfac958f2b05459511dc596f75dad6cb9d0b))

### Fixes

- Docs: a free key answers the basics on its quota, and examples pass a key ([`5757aa8`](https://github.com/internetdata/sdk-go/commit/5757aa8c795066f83565a32ceac681908ddc742c))

## 3.1.0 - 2026-12-03

### Features

- Add reverse_ip, reverse_asn, reverse_ns, reverse_mx and a domain's company; deprecate hosted_domains and cohosted_domains ([`05e9fff`](https://github.com/internetdata/sdk-go/commit/05e9fffc918be013b5b83ff3019aa98f4094bdda))

## 3.0.0 - 2026-11-29

### Breaking changes

- Move the module path to /v3 ([`d9f49a3`](https://github.com/internetdata/sdk-go/commit/d9f49a37fd9ed0b39aaab358d55467403ea331c1))
- A capped answer raises quota_exceeded; absent members read nil ([`bd24ba9`](https://github.com/internetdata/sdk-go/commit/bd24ba96f3356f2e6abc0d015d6f83b69479371d))
- Spec 2026.11.29: `TrialExpired` is gone, and `CapReached` is on every answer to a key, so the one-minute cache cap keys on it alone ([`bd24ba9`](https://github.com/internetdata/sdk-go/commit/bd24ba96f3356f2e6abc0d015d6f83b69479371d))
- Middleware: a capped lookup fails open with nothing attached, `FailClosed` refuses it, and it logs at error level, naming quota_exceeded, at most once a minute ([`bd24ba9`](https://github.com/internetdata/sdk-go/commit/bd24ba96f3356f2e6abc0d015d6f83b69479371d))

## 2.21.0 - 2026-11-29

### Fixes

- Read an answer without company or abuse, each reading empty ([`52b0624`](https://github.com/internetdata/sdk-go/commit/52b062436b84084fb1c236ffc38509424855b3b5))
- README: what a lookup without a key answers ([`71d05da`](https://github.com/internetdata/sdk-go/commit/71d05da18a1bf633c26734bbd916c885f9d46735))

## 2.20.1 - 2026-11-28

### Fixes

- Refuse a cache TTL under 100ns instead of crashing ([`7f3bf1f`](https://github.com/internetdata/sdk-go/commit/7f3bf1f92b45efd5f9787a6ad726c49c5ae1e082))

## 2.20.0 - 2026-11-28

### Features

- Middleware: AllowBots sends only a crawler's User-Agent, at most four an address ([`6da517a`](https://github.com/internetdata/sdk-go/commit/6da517a09277de51e1ceebf98c35240ba60b1fc1))

### Fixes

- Spec 2026.11.27: the free plan's trial is a window, never a UTC month ([`6a3b2e8`](https://github.com/internetdata/sdk-go/commit/6a3b2e8090d08f7205e612833937aa37997753fb))
- Middleware: a condition on the verdict is no plan gap for a request that sent no agent ([`9bfc940`](https://github.com/internetdata/sdk-go/commit/9bfc940633452f37624d86ba67b332f6ffe9958d))
- Middleware: a bogon's answer reports no missing member ([`d9aef0a`](https://github.com/internetdata/sdk-go/commit/d9aef0ab0a3dbe5922291474b2151bc4d6d58847))

## 2.19.0 - 2026-11-26

### Fixes

- Read a keyless answer without the bot, carrier, satellite and service flags ([`f3864a2`](https://github.com/internetdata/sdk-go/commit/f3864a2c5c3dcf11e9dc503692d2a74e29d8c8bd))

## 2.18.1 - 2026-11-26

### Fixes

- Refuse a user agent on the AS and domain lookups ([`d5f2d6b`](https://github.com/internetdata/sdk-go/commit/d5f2d6bdfb9251aefc56fe9bc698bb4eb2e4eae9))

## 2.18.0 - 2026-11-25

### Features

- Send a visitor's user agent with a lookup or a batch ([`bab6b77`](https://github.com/internetdata/sdk-go/commit/bab6b77b0705fdacae30a01d5816d90fecf8af27))
- Middleware: AllowBots lets a verified crawler through ([`33117c9`](https://github.com/internetdata/sdk-go/commit/33117c98b13c966225b89abc2eaf098db2c4f25e))

### Fixes

- Re-pin the spec to 2026.11.25: a paid field's description names a paid plan or the trial ([`1f12f60`](https://github.com/internetdata/sdk-go/commit/1f12f60130c06b62d96f1220f62916bc4756e59e))

## 2.17.0 - 2026-11-24

### Features

- Match a condition on a list member when any element matches ([`f08af5f`](https://github.com/internetdata/sdk-go/commit/f08af5ff9f5b882384fbb964a0151b1d6ad897e8))

### Fixes

- Hold every first_seen and last_seen to a full date, on spec 2026.11.23 ([`af8cc98`](https://github.com/internetdata/sdk-go/commit/af8cc9809f411ae84e18c76ac0b9b885f5719c3c))

## 2.16.2 - 2026-11-23

### Fixes

- Comments: whose bot an unverified address claims, on spec 2026.11.22 ([`b713679`](https://github.com/internetdata/sdk-go/commit/b7136797eb0c3665b2bcd64c2bf76d17364a3cf9))

## 2.16.1 - 2026-11-23

### Fixes

- Refuse an AS answered without its country or RPKI status ([`1876486`](https://github.com/internetdata/sdk-go/commit/1876486895bb7000782b38403e07d2f1dc7183a4))
- Tests: a value added to an answer's vocabulary is handed back ([`fc0fe15`](https://github.com/internetdata/sdk-go/commit/fc0fe15cae0f40925096b8a061c44f4925fb2626))

## 2.16.0 - 2026-11-22

### Features

- Read is_bot and the bot row, on spec 2026.11.21 ([`26342f7`](https://github.com/internetdata/sdk-go/commit/26342f7c3a5744d7d9d8d2487d88afd79e67183e))
- README: the bot flag on every plan, and whose bot it is on a paid plan ([`b8c3661`](https://github.com/internetdata/sdk-go/commit/b8c366166d70d0025615ba272c4a9b913030468e))

### Fixes

- Comments: the free plan counts its trial by the UTC month ([`fe1a949`](https://github.com/internetdata/sdk-go/commit/fe1a9491ec1d29abbbcbd7ed4fe7b851c0b432f9))

## 2.15.0 - 2026-11-20

### Features

- Read a paid domain answer's hosting, co-hosted domains, home page, redirects and backlinks ([`b834503`](https://github.com/internetdata/sdk-go/commit/b834503addddb4cf40d804548458c9b118a69929))

### Fixes

- README: what a paid domain answer adds, and the free plan's usage without a period ([`86f4d1d`](https://github.com/internetdata/sdk-go/commit/86f4d1daf9c3bc1226b0e8f142f698e8de0be072))

## 2.14.3 - 2026-11-20

### Fixes

- Re-pin the spec to 2026.11.20: the trial without a count, and no per-minute limit ([`405b3fc`](https://github.com/internetdata/sdk-go/commit/405b3fcc1fce19cdbfb7faf1ffd216abebef1b5f))

## 2.14.2 - 2026-11-19

### Fixes

- Cache a spent trial's or a reached cap's answer for a minute at most ([`0f62fa3`](https://github.com/internetdata/sdk-go/commit/0f62fa3709f1943e68426f3d08f8424992c4e9bf))

## 2.14.1 - 2026-11-18

### Fixes

- Re-pin the spec to 2026.11.17 as republished: KEY_OVER_HTTP on the account 403 ([`d46f13c`](https://github.com/internetdata/sdk-go/commit/d46f13c54aae80e0fc3af516aa06527896d69238))

## 2.14.0 - 2026-11-17

### Features

- Read cap_reached on a paid answer past its overage cap ([`d6e527c`](https://github.com/internetdata/sdk-go/commit/d6e527c9b9cb7552cc383297f1993d3518db342f))

## 2.13.0 - 2026-11-16

### Features

- Read an AS's rank, neighbors and hosted domains, and the plan's name ([`a81ee6e`](https://github.com/internetdata/sdk-go/commit/a81ee6ec71d69b963c37820527ecbdb1cb5336d5))

## 2.12.0 - 2026-11-15

### Features

- Read hosted_domains' 10 most popular domains ([`480d856`](https://github.com/internetdata/sdk-go/commit/480d856e7378c310720ad756b36721818d708b3f))

## 2.11.1 - 2026-11-14

### Fixes

- Re-pin the spec to 2026.11.13 as republished: the ip.lookup scope 403 ([`884022b`](https://github.com/internetdata/sdk-go/commit/884022b279fd969957183021d6770362d578f927))

## 2.11.0 - 2026-11-14

### Features

- Add the framework middleware core ([`9c786f0`](https://github.com/internetdata/sdk-go/commit/9c786f09f88175aaedc7075a10d7c790bbfc1e49))

## 2.10.0 - 2026-11-13

### Features

- Look up an address, an AS or a domain: Lookup, LookupBatch, LookupASN and LookupDomain ([`18b3b9b`](https://github.com/internetdata/sdk-go/commit/18b3b9b8e776f5edbfd717dd83eb80b7afe2d32c))
- Default to https://api.internetdata.io, and sign in at the apex ([`d782bf6`](https://github.com/internetdata/sdk-go/commit/d782bf69f48598dfdbdd7079f59533784d0b8bcc))
- Name the SDK in every request's User-Agent ([`922a314`](https://github.com/internetdata/sdk-go/commit/922a314a01c5afe52ede424b8c6bb6ba4d4449f4))

### Fixes

- Re-pin the spec to 2026.11.13: the lookups ([`f3e3978`](https://github.com/internetdata/sdk-go/commit/f3e3978cb46e614667d4e99e65d772505cfa475d))

## 2.9.1 - 2026-11-09

### Fixes

- Re-pin the spec to 2026.11.08: the token and revoke descriptions ([`602ac69`](https://github.com/internetdata/sdk-go/commit/602ac699f89e58cee37d8c3b23c59a9fe14ceb41))
- Restore v2.8's download signatures, and ask for a build with AtBuild ([`b01390f`](https://github.com/internetdata/sdk-go/commit/b01390fee8a2c02ff7315856d57863999db3d234))

## 2.9.0 - 2026-11-07

### Features

- Download a named build: DownloadURL, Download, DownloadFile and DownloadBytes take Build ([`d9b936e`](https://github.com/internetdata/sdk-go/commit/d9b936ea6a52922dbc7b4c6e64f3c78c21d5fd5d))

## 2.8.6 - 2026-11-06

### Fixes

- Re-pin the spec to 2026.11.05: the download's build parameter ([`f5caa1c`](https://github.com/internetdata/sdk-go/commit/f5caa1c79a87cfb35db690a0869e879aabea1419))

## 2.8.5 - 2026-11-03

### Fixes

- Re-pin the spec to 2026.11.02: ID and IDs in its descriptions ([`8aa3d4c`](https://github.com/internetdata/sdk-go/commit/8aa3d4cbb8b168d5c5a124e86d1d23ba08933613))
- Write ID and IDs in prose, never id or ids ([`6f00318`](https://github.com/internetdata/sdk-go/commit/6f003183635fbe18fa7f3275bf0f5d26fa850645))
- Refuse an OAuth answer whose required member is null ([`2bb99ea`](https://github.com/internetdata/sdk-go/commit/2bb99ead571e78e28055c05353c5f8708b1464ed))

## 2.8.4 - 2026-10-30

### Fixes

- Read a date-time in RFC 3339's form alone, its T and Z in either case ([`e1dd7dd`](https://github.com/internetdata/sdk-go/commit/e1dd7ddaae3394fd2654ac80b275199a81b30cc1))

## 2.8.3 - 2026-10-22

### Fixes

- Read a Retry-After date and a date-time only in the zones they allow ([`8f18778`](https://github.com/internetdata/sdk-go/commit/8f18778ef4d932367f4682401fb38daa960ad718))

## 2.8.2 - 2026-10-21

### Fixes

- Re-pin the spec to 2026.10.21: a 403 for a refused address ([`8d2b165`](https://github.com/internetdata/sdk-go/commit/8d2b165326d9f156153b0c5d25645758c0aa7f32))

## 2.8.1 - 2026-10-18

### Fixes

- Re-pin the spec to 2026.10.18: client_id_issued_at is int64 ([`1ed5779`](https://github.com/internetdata/sdk-go/commit/1ed577905ad0dd04776b53c983ea1db5f31c0f0f))

## 2.8.0 - 2026-10-18

### Features

- Add Oauth.Register, for RFC 7591 dynamic client registration ([`34b696d`](https://github.com/internetdata/sdk-go/commit/34b696d78f37436c977370bbb0121dff1fcba11a))

## 2.7.0 - 2026-10-17

### Features

- Re-pin the spec to 2026.10.16: dynamic client registration ([`476d112`](https://github.com/internetdata/sdk-go/commit/476d11246e1b5bca91d297f93f870d6546c50284))

## 2.6.5 - 2026-10-16

### Fixes

- Re-pin the spec to 2026.10.15: three descriptions in US spelling ([`b3431fb`](https://github.com/internetdata/sdk-go/commit/b3431fb8293bd0bad71a9476405258f28a124a9f))

## 2.6.4 - 2026-10-13

### Fixes

- Re-pin the spec to 2026.10.13: Open databases come with a license ([`f4fbee3`](https://github.com/internetdata/sdk-go/commit/f4fbee3aab990ce2bb556237473ed23342e5e05f))

## 2.6.3 - 2026-10-12

### Fixes

- Trim the API key, and refuse one holding a control character ([`e0ad659`](https://github.com/internetdata/sdk-go/commit/e0ad6596e175826a2ae8baa6da01b6cff107889e))

## 2.6.2 - 2026-10-10

### Fixes

- Re-pin the spec to 2026.10.09: rotating a key needs apikeys.reveal ([`a89a9ee`](https://github.com/internetdata/sdk-go/commit/a89a9ee86c0514397b6b38c079ac92efd43539d4))

## 2.6.1 - 2026-10-09

### Fixes

- Retry an answer a database call cannot read, as a server error with its status ([`590369e`](https://github.com/internetdata/sdk-go/commit/590369e67363a729b771bab364a3305592b45663))
- Read a Retry-After as digits or an HTTP date, and nothing else ([`7d20e4a`](https://github.com/internetdata/sdk-go/commit/7d20e4a7efe51f59adcaa1c0d24e767d6f5de9da))

## 2.6.0 - 2026-10-09

### Features

- Re-pin the spec to 2026.10.08, adding the Open databases' open flag ([`bb04173`](https://github.com/internetdata/sdk-go/commit/bb0417333177fbffa5e73dc42e29f345c8d58496))

## 2.5.1 - 2026-10-04

### Fixes

- Re-pin the spec to 2026.10.03: metadata needs no license ([`82af7fa`](https://github.com/internetdata/sdk-go/commit/82af7fa4cc7ecdc1468e46dcc1a811e708069504))

## 2.5.0 - 2026-09-29

### Features

- Add the authorization code sign-in, with PKCE ([`948f6e3`](https://github.com/internetdata/sdk-go/commit/948f6e315d5858f3b51de553c56b0da931f4e6d4))

## 2.4.1 - 2026-09-28

### Fixes

- Compile on 32-bit platforms again ([`a20cc44`](https://github.com/internetdata/sdk-go/commit/a20cc440bdb835c21da6f65466819415b34c3d6c))

## 2.4.0 - 2026-09-27

### Features

- Re-pin the spec to 2026.09.26, adding its evaluation-sample fields ([`25cd942`](https://github.com/internetdata/sdk-go/commit/25cd9422b6508f93bcedda812316ad525c71fa1a))

### Fixes

- Drop every trailing slash, and bound an overlong Retry-After ([`f0603b0`](https://github.com/internetdata/sdk-go/commit/f0603b084c8db0b1f40f4c9d44a97c64025e81ef))
- Fail DownloadBytes on a length no process can hold, never panic ([`8037284`](https://github.com/internetdata/sdk-go/commit/8037284ae945f28013bf506cba4ae90e443a0cf7))
- End the poll's sleep at its deadline, and saturate a server's values ([`31be056`](https://github.com/internetdata/sdk-go/commit/31be056b047d044562e0cd8456e5f928a5493d1a))

## 2.3.1 - 2026-09-22

### Fixes

- Stop explaining in the docs how a private database is hidden ([`74a1d2e`](https://github.com/internetdata/sdk-go/commit/74a1d2e3f78cb0a2f3956ea667c8d5c57ce7c45b))
