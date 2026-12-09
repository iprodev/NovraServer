<div dir="rtl">

# Novra Server

[English](README.md) · **فارسی**

`novra-server` سمت سرور [Novra](https://github.com/iprodev/Novra) است؛ Novra مردم را از شبکه‌های به‌شدت
سانسورشده به اینترنت آزاد می‌رساند، حتی در زمان قطعی، وقتی تنها چیزی که هنوز از
کشور خارج می‌شود DNS از طریق resolverهای داخلی است. این برنامه روی ماشینی بیرون
از شبکه‌ی سانسورشده اجرا می‌شود، برای zone خودش به DNS جواب می‌دهد و ترافیک
کلاینت‌هایش را از همان‌جا جلو می‌برد. یک فایل اجرایی است و فایل تنظیمات ندارد.

Novra سه مخزن است:

| مخزن | چیست |
|------|------|
| [NovraCore](https://github.com/iprodev/NovraCore) | موتور، کلاینت خط فرمان `novra` و سرویس آن `novrad` |
| **NovraServer** (همین) | `novra-server`، برنامه‌ای که گرداننده‌ی سرور اجرا می‌کند |
| [Novra](https://github.com/iprodev/Novra) | اپ اندروید |

خود تونل، هر دو سرش، در هسته است؛ آن‌جا هر تغییر یک سر با سر دیگر تست می‌شود.
این مخزن روی سمت سرور هسته یک خط فرمان می‌گذارد و نتیجه را با کلاینت واقعی تست
می‌کند.

## دانلود

هر نسخه در [صفحه‌ی Releases](https://github.com/iprodev/NovraServer/releases) فایل‌های اجرایی آماده برای لینوکس
(از جمله روترهای MIPS)، ویندوز، macOS و اندروید دارد و hash‌های SHA-256 آن‌ها در
`sha256sums.txt` است. سرور لینوکس ۶۴ بیتی `novra-server-linux-amd64` (یا `-arm64`)
را می‌خواهد:

</div>

```sh
curl -LO https://github.com/iprodev/NovraServer/releases/latest/download/novra-server-linux-amd64
chmod +x novra-server-linux-amd64
```

<div dir="rtl">

## اجرای سرور

سرور ماشینی بیرون از شبکه‌ی سانسورشده است، مثلاً یک VPS. یک رکورد `NS` برای zone تونل، مثلاً
`t.example.com`، بسازید که به نامی اشاره کند که به IP سرور می‌رسد. پورت 53 را برای
UDP و TCP باز کنید و بعد:

</div>

```sh
novra-server keygen -key server.key
novra-server run -zone t.example.com -key server.key
```

<div dir="rtl">

فایل کلید، کلید خصوصی سرور را دارد و هیچ‌وقت بازنویسی نمی‌شود؛
`novra-server pubkey -key server.key` کلید عمومی‌اش را دوباره چاپ می‌کند.

## ساختن لینک

کلاینت یک لینک `novra://` می‌خواهد: zone، کلید عمومی سرور و resolverهایی که
کوئری‌ها از آن‌ها فرستاده می‌شوند در آن است. یکی بسازید و resolverهایی را که کاربرانش باید امتحان کنند بنویسید:

</div>

```sh
novra-server link -zone t.example.com -key server.key -resolver 8.8.8.8 -resolver 1.1.1.1
```

<div dir="rtl">

به هر resolver از چهار راه می‌شود وصل شد. می‌توانید آن‌ها را با هم بدهید؛ کلاینت
از هر کدام که بهتر جواب بدهد بیشتر استفاده می‌کند:

| resolver                                  | راه اتصال                  |
|-------------------------------------------|----------------------------|
| `192.0.2.1`                               | UDP                        |
| `tcp://192.0.2.1`                         | TCP                        |
| `tls://192.0.2.1`                         | DNS over TLS               |
| `tls://dns.example#192.0.2.1`             | DNS over TLS با نام        |
| `https://192.0.2.1/dns-query`             | DNS over HTTPS             |
| `https://dns.example/dns-query#192.0.2.1` | DNS over HTTPS با نام      |

اگر resolver را با نام می‌دهید، IP آن را هم بعد از `#` بنویسید: Novra هیچ‌وقت نام
resolver را از سیستم نمی‌پرسد، چون جواب ممکن است جعلی باشد.

**کمتر شبیه تونل بودن.** موقع ساختن لینک `-stealth` را اضافه کنید تا نام کوئری‌های
کلاینت حدود نصف شود و labelها طول ثابت نداشته باشند. دانلود تقریباً فرقی نمی‌کند؛
آپلود چند برابر کندتر می‌شود. با `-record aaaa` جواب‌ها به‌جای رکورد متنی به شکل
آدرس IPv6 می‌آیند؛ این از resolverهایی که TXT را می‌بندند یا محدود می‌کنند رد
می‌شود، با حدود نصف سرعت دانلود. سرور برای هیچ‌کدام تنظیمی نمی‌خواهد.

`-name` نامی را که مردم در کلاینتشان می‌بینند به پروفایل می‌دهد.

**یک سرور dnstt موجود.** Novra قالب dnstt را در هر دو جهت حرف می‌زند. لینک یک سرور
dnstt معمولی که به یک پراکسی SOCKS5 وصل است با
`-protocol dnstt -exit socks5 -pubkey <کلید عمومی آن سرور>` ساخته می‌شود، و
`novra-server run -protocol dnstt` به کلاینت‌های dnstt معمولی سرویس می‌دهد.

## سرور با هر اتصال چه می‌کند

در حالت پیش‌فرض (`-mode relay`) به هر جایی که کلاینت بخواهد وصل می‌شود. دو گزینه
این را محدود می‌کنند: `-allow-ports 80,443` فقط همان پورت‌ها را اجازه می‌دهد، و
آدرس‌های شبکه‌ی خود سرور (loopback، خصوصی و مانند آن) رد می‌شوند مگر اینکه
`-allow-private` داده شود.

با `-mode pipe -upstream HOST:PORT` همه‌ی اتصال‌ها به یک جا می‌روند، مثلاً یک پراکسی
SOCKS5؛ لینک چنین سروری با `-exit socks5` ساخته می‌شود.

`-listen` آدرسی را که به DNS جواب داده می‌شود عوض می‌کند (`:53`، روی UDP و TCP) و
`-v` لاگ بیشتری می‌نویسد. `novra-server help` همه‌ی دستورها را چاپ می‌کند.

## کلاینت‌ها

مردم با کلاینت خط فرمان [NovraCore](https://github.com/iprodev/NovraCore) (`novra connect 'novra://…'`) یا با
[اپ اندروید](https://github.com/iprodev/Novra) وصل می‌شوند؛ لینک را آن‌جا می‌چسبانند.

## ساخت

به Go نیاز دارد (نسخه در [`go.mod`](go.mod)). به هیچ ابزار C نیازی نیست.

</div>

```sh
make            # checks, tests, and a build into ./bin
make cross      # static binaries for every release target into ./dist
```

<div dir="rtl">

سرور روی هسته ساخته می‌شود، به شکل ماژول Go و با نسخه‌ای که `go.mod` می‌گوید؛
`novra-server version` می‌گوید کدام. تست‌ها `novra-server` و کلاینت `novra` همان
هسته را می‌سازند، یکی را رو به دیگری اجرا می‌کنند و یک دانلود از تونل رد می‌کنند
(`go test -short ./...` این را کنار می‌گذارد).

## مجوز

Copyright © 2026 The Novra Authors.

Novra نرم‌افزار آزاد است و تحت [مجوز GNU Affero General Public License نسخه‌ی ۳ یا
بالاتر](LICENSE) منتشر می‌شود. استفاده، بررسی، تغییر و اشتراک آن آزاد است. اگر آن را
منتشر کنید، یا نسخه‌ی تغییریافته‌ای را اجرا کنید که دیگران از طریق شبکه از آن استفاده
می‌کنند (مثلاً یک `novra-server` تغییریافته)، باید کد منبع نسخه‌ی خودتان را با همین
مجوز در اختیار آن‌ها بگذارید.

</div>
