// 最初に描く前に、設定で選んだ明暗を当てる。ここで読み込みを待たせるのは、違う明るさの画面を一瞬でも見せないため
try { document.documentElement.style.colorScheme = JSON.parse(localStorage.getItem("pref"))?.theme || ""; } catch { /* 読めなければ端末に合わせる */ }
