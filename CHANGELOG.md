# Changelog

## [0.20.5](https://github.com/crevissepartners/projmux/compare/v0.20.4...v0.20.5) (2027-01-02)


### Features

* **agent:** run Grok as a process Agent ([#2024](https://github.com/crevissepartners/projmux/issues/2024)) ([102e631](https://github.com/crevissepartners/projmux/commit/102e63182953e20366e85ea299b453e67f4e7a81))

## [0.20.4](https://github.com/crevissepartners/projmux/compare/v0.20.3...v0.20.4) (2027-01-02)


### Bug Fixes

* **agent:** answer a refused relaunch at once when a turn was recorded ([#2023](https://github.com/crevissepartners/projmux/issues/2023)) ([a6b3c30](https://github.com/crevissepartners/projmux/commit/a6b3c30556dd379bb4cee039454526af71511ef6))
* **agent:** let a confirmed relaunch overlap a turn record ([#2022](https://github.com/crevissepartners/projmux/issues/2022)) ([39152d9](https://github.com/crevissepartners/projmux/commit/39152d95e80f5fa220ebea01feabb2750a58beb0))
* **sdk:** answer a relaunch preview at once when its Agent changes ([#2020](https://github.com/crevissepartners/projmux/issues/2020)) ([8346060](https://github.com/crevissepartners/projmux/commit/834606014ec71dfd37eb1eb9cd1c406b944830b3))

## [0.20.3](https://github.com/crevissepartners/projmux/compare/v0.20.2...v0.20.3) (2027-01-01)


### Features

* **agent:** record who sent the message that woke an Agent ([#2017](https://github.com/crevissepartners/projmux/issues/2017)) ([0176dbf](https://github.com/crevissepartners/projmux/commit/0176dbfc7daed760350219048486137df1764471))
* **sdk:** stop a process Agent only while it is idle ([#2018](https://github.com/crevissepartners/projmux/issues/2018)) ([b24ee42](https://github.com/crevissepartners/projmux/commit/b24ee42af30c5e4f86960ae5ce6d0403538f5cf3))


### Bug Fixes

* **agent:** deliver an input sent while a relaunch commits its launch ([#2012](https://github.com/crevissepartners/projmux/issues/2012)) ([67f3f5e](https://github.com/crevissepartners/projmux/commit/67f3f5e5f937e21f9848f15a60cdbcf79f885d17))
* **agent:** deliver input to an Antigravity turn not yet recorded ([#2015](https://github.com/crevissepartners/projmux/issues/2015)) ([5271e91](https://github.com/crevissepartners/projmux/commit/5271e910747a1159868b06164497e5f6eb23386b))
* **agent:** deliver input to an Antigravity turn the Registry has not recorded yet ([5271e91](https://github.com/crevissepartners/projmux/commit/5271e910747a1159868b06164497e5f6eb23386b))
* **agent:** interrupt a turn the Registry has not recorded yet ([#2014](https://github.com/crevissepartners/projmux/issues/2014)) ([ed1e74d](https://github.com/crevissepartners/projmux/commit/ed1e74dbcffa77129712a7e80c760afe1adc1022))
* **agent:** keep delivered messages from blocking every send ([#2019](https://github.com/crevissepartners/projmux/issues/2019)) ([d32f7d2](https://github.com/crevissepartners/projmux/commit/d32f7d21ac7f9c0ec9e9afbf9669ab5cb1f2aed7))
* **agent:** start a turn when a deliver meets one that just ended ([#2016](https://github.com/crevissepartners/projmux/issues/2016)) ([72c0961](https://github.com/crevissepartners/projmux/commit/72c09616b4e54f01b542be6138928293432623f8))

## [0.20.2](https://github.com/crevissepartners/projmux/compare/v0.20.1...v0.20.2) (2027-01-01)


### Features

* **usage:** collect the Antigravity weekly limit from agy usage ([#2010](https://github.com/crevissepartners/projmux/issues/2010)) ([4c0c43c](https://github.com/crevissepartners/projmux/commit/4c0c43ce169713605291201933d2528f469d99d1))

## [0.20.1](https://github.com/crevissepartners/projmux/compare/v0.20.0...v0.20.1) (2026-12-31)


### Features

* **agent:** preserve Antigravity process identity during recovery ([#1961](https://github.com/crevissepartners/projmux/issues/1961)) ([f1ee1c8](https://github.com/crevissepartners/projmux/commit/f1ee1c892bdd051288c4239e5b61f252b72668a3))
* **antigravity:** add duplex ACP v1 transport ([#1957](https://github.com/crevissepartners/projmux/issues/1957)) ([cd715d6](https://github.com/crevissepartners/projmux/commit/cd715d61d474cecd222e63e2216614721fc8be77))
* **antigravity:** encode bounded inline image blocks for ACP prompts ([#1973](https://github.com/crevissepartners/projmux/issues/1973)) ([6bd8645](https://github.com/crevissepartners/projmux/commit/6bd8645021837ad61903006036548ee913e1115b))
* **antigravity:** open ACP sessions and verify profile options ([#1958](https://github.com/crevissepartners/projmux/issues/1958)) ([cb3da1e](https://github.com/crevissepartners/projmux/commit/cb3da1ede1a07c7f771c0edb4b40c20969095ead))
* **approvals:** check offered Antigravity decisions under lock ([#1993](https://github.com/crevissepartners/projmux/issues/1993)) ([ee04ac9](https://github.com/crevissepartners/projmux/commit/ee04ac93111eace74dd6e801e06a6ab0b597bf3b))
* **approvals:** enable one-time Antigravity process decisions ([#1995](https://github.com/crevissepartners/projmux/issues/1995)) ([670f64f](https://github.com/crevissepartners/projmux/commit/670f64f3c5ec6bce1287f98ed72fbf9f1e42ec1b))
* **approvals:** synchronize Antigravity owner decisions ([#1994](https://github.com/crevissepartners/projmux/issues/1994)) ([8d9d3be](https://github.com/crevissepartners/projmux/commit/8d9d3bea19adb31000df6f09964dcc8cce2f75d3))
* **cli:** attach images to Antigravity process turns ([#1978](https://github.com/crevissepartners/projmux/issues/1978)) ([974d1f7](https://github.com/crevissepartners/projmux/commit/974d1f747ab9d3651d1dea7d55c67a2442d5d77e))
* **process:** admit Antigravity answers against exact saved questions ([#2003](https://github.com/crevissepartners/projmux/issues/2003)) ([d91cde7](https://github.com/crevissepartners/projmux/commit/d91cde79e02e6c14e215541f3e99c77f6534fbda))
* **process:** answer Antigravity forms through the owned control channel ([#2000](https://github.com/crevissepartners/projmux/issues/2000)) ([541037c](https://github.com/crevissepartners/projmux/commit/541037c77458db8fcbad4057fa195a1eafb891d4))
* **process:** answer Antigravity questions from the CLI and SDK ([#2004](https://github.com/crevissepartners/projmux/issues/2004)) ([ccc359a](https://github.com/crevissepartners/projmux/commit/ccc359a0bfd0417367cf1ff57576d2719e06d88c))
* **process:** answer retained Antigravity forms through the owned control channel ([541037c](https://github.com/crevissepartners/projmux/commit/541037c77458db8fcbad4057fa195a1eafb891d4))
* **process:** cancel unhandled ACP elicitation requests before the next turn ([#1997](https://github.com/crevissepartners/projmux/issues/1997)) ([68b3f10](https://github.com/crevissepartners/projmux/commit/68b3f10118af22b4acc1a259a09404418769a530))
* **process:** exchange Agent messages with Antigravity Agents ([#2005](https://github.com/crevissepartners/projmux/issues/2005)) ([7fc014d](https://github.com/crevissepartners/projmux/commit/7fc014d35e7afdce7832eba3392712835eb21674))
* **processhost:** answer one-shot Antigravity permissions ([#1985](https://github.com/crevissepartners/projmux/issues/1985)) ([47629fb](https://github.com/crevissepartners/projmux/commit/47629fbf61993dc0cabe4b9715bbd2dbe1ad2b90))
* **processhost:** answer one-shot Antigravity permissions through the owner ([47629fb](https://github.com/crevissepartners/projmux/commit/47629fbf61993dc0cabe4b9715bbd2dbe1ad2b90))
* **processhost:** bind Antigravity permissions to active turns ([#1980](https://github.com/crevissepartners/projmux/issues/1980)) ([c76a455](https://github.com/crevissepartners/projmux/commit/c76a455eb756d7852673636fff1cb60a7312abe9))
* **processhost:** enable Antigravity creation and owned text turns ([#1965](https://github.com/crevissepartners/projmux/issues/1965)) ([748c2bb](https://github.com/crevissepartners/projmux/commit/748c2bb05e60df3c44f3b40d03ad5edce892699f))
* **processhost:** interrupt the active Antigravity turn without stopping its owner ([#1971](https://github.com/crevissepartners/projmux/issues/1971)) ([b143d53](https://github.com/crevissepartners/projmux/commit/b143d53ed0572165c9b1d0ad87fe45d0910618da))
* **processhost:** own Antigravity ACP session lifetimes ([#1959](https://github.com/crevissepartners/projmux/issues/1959)) ([a4c46de](https://github.com/crevissepartners/projmux/commit/a4c46debd4eb33ccd8139c157a2581fa21216839))
* **processhost:** prepare Antigravity launch and compose prompt guidance ([#1963](https://github.com/crevissepartners/projmux/issues/1963)) ([0ecca10](https://github.com/crevissepartners/projmux/commit/0ecca10c088804d085683cc127da1d5727f876fa))
* **processhost:** relaunch Antigravity on its recorded ACP session ([#1967](https://github.com/crevissepartners/projmux/issues/1967)) ([98cca9a](https://github.com/crevissepartners/projmux/commit/98cca9aad4f8f1a5b3134051947aa9da71540f53))
* **processhost:** resume Antigravity agents in their recorded ACP sessions ([#1966](https://github.com/crevissepartners/projmux/issues/1966)) ([e29bf69](https://github.com/crevissepartners/projmux/commit/e29bf69aab1b840d780da4d1d2674220da72616f))
* **processhost:** serve owned Antigravity text turns and observations ([#1962](https://github.com/crevissepartners/projmux/issues/1962)) ([edb74aa](https://github.com/crevissepartners/projmux/commit/edb74aa948a6047a80c31950a2770c1c6980efb3))
* **processhost:** steer running Antigravity turns over ACP ([#1972](https://github.com/crevissepartners/projmux/issues/1972)) ([f7c53e3](https://github.com/crevissepartners/projmux/commit/f7c53e3b4d414f0add2c231aea93d7a20e09c415))
* **processhost:** transport Antigravity images over the owner socket ([#1976](https://github.com/crevissepartners/projmux/issues/1976)) ([c9964cb](https://github.com/crevissepartners/projmux/commit/c9964cbd151d7899720d5c0236f9a924cf117ce4))
* **process:** read past Antigravity conversations ([#2007](https://github.com/crevissepartners/projmux/issues/2007)) ([5d4bd0b](https://github.com/crevissepartners/projmux/commit/5d4bd0b144281d80f01e856781d46cb1c2aa8a46))
* **process:** retain ACP form requests and prevent duplicate control replies ([#1998](https://github.com/crevissepartners/projmux/issues/1998)) ([d4260f0](https://github.com/crevissepartners/projmux/commit/d4260f03d6fd65078e43feb0a36f3e228eb84317))
* **process:** show Antigravity approval notifications and turn badges ([#1996](https://github.com/crevissepartners/projmux/issues/1996)) ([c19d4cf](https://github.com/crevissepartners/projmux/commit/c19d4cf0d4b70f902fc8c015cfaf4507cc0cece6))
* **process:** track Antigravity form displays and original deadlines ([#2002](https://github.com/crevissepartners/projmux/issues/2002)) ([da5443c](https://github.com/crevissepartners/projmux/commit/da5443c9511084d574a1bd0c7c9a4c6e781f414b))
* **process:** validate Antigravity form fields before retention ([#1999](https://github.com/crevissepartners/projmux/issues/1999)) ([38649b7](https://github.com/crevissepartners/projmux/commit/38649b7c9d38f4101564b9e4119b1d219b9b3dd9))
* **registry:** track Antigravity process conversations ([#1960](https://github.com/crevissepartners/projmux/issues/1960)) ([bb06b65](https://github.com/crevissepartners/projmux/commit/bb06b65128c666354b8c560c89abcc486922cf64))
* **sdk:** send images with Antigravity process turns ([#1977](https://github.com/crevissepartners/projmux/issues/1977)) ([372ac23](https://github.com/crevissepartners/projmux/commit/372ac2363b83d59245af30409fe54b5bde966e1a))


### Bug Fixes

* **agentcatalog:** report Antigravity process capabilities ([#1969](https://github.com/crevissepartners/projmux/issues/1969)) ([ac971b2](https://github.com/crevissepartners/projmux/commit/ac971b2459fa4d590af31baf753e1cc942545155))
* **agent:** check a tmux Codex message again when its route was not judged ([#1933](https://github.com/crevissepartners/projmux/issues/1933)) ([8acc549](https://github.com/crevissepartners/projmux/commit/8acc5491c93c5483fcc977a5196b5ce0e4d88d3c))
* **agent:** hide the Registry path in a detached owner's first reply ([#1932](https://github.com/crevissepartners/projmux/issues/1932)) ([c795544](https://github.com/crevissepartners/projmux/commit/c79554469c1108449ee629b157a870b1ba21222b))
* **agent:** hide the state directory in a detached owner's first reply ([#1938](https://github.com/crevissepartners/projmux/issues/1938)) ([0b5ad6d](https://github.com/crevissepartners/projmux/commit/0b5ad6d5edb0e6de6936e9ce914f7c0857fa33a9))
* **agent:** keep an earlier run's attention record from blocking a resume ([#1945](https://github.com/crevissepartners/projmux/issues/1945)) ([5ac5d18](https://github.com/crevissepartners/projmux/commit/5ac5d182ba50a611b90609bf300b2bde772dc3b1))
* **agent:** name the Registry lock holder when a detached start gives up ([#1944](https://github.com/crevissepartners/projmux/issues/1944)) ([ac0bde9](https://github.com/crevissepartners/projmux/commit/ac0bde967a7119076f374c83af127f9f9f5d1fa7))
* **agent:** pass current guidance and link rules when a process Agent resumes ([#1956](https://github.com/crevissepartners/projmux/issues/1956)) ([a51d1fb](https://github.com/crevissepartners/projmux/commit/a51d1fb2e89e126fe762168080073bd0c45a6530))
* **agent:** say why a process Agent started without its link rules ([#1942](https://github.com/crevissepartners/projmux/issues/1942)) ([f39cd67](https://github.com/crevissepartners/projmux/commit/f39cd673cc3fe7f1b52e5cd2d5319976cfa4b13f))
* **agent:** stop a process Agent only on proof its run is over ([#1946](https://github.com/crevissepartners/projmux/issues/1946)) ([cf39b4b](https://github.com/crevissepartners/projmux/commit/cf39b4bbbc4da52f54ef93327d4b77ff2df024d1))
* **agent:** take back the Agent of a create that is refused or cancelled ([#1949](https://github.com/crevissepartners/projmux/issues/1949)) ([1d37c09](https://github.com/crevissepartners/projmux/commit/1d37c095c58c182019770f0c31200ae443685ef1))
* **antigravity:** handle bounded inline image replay during session load ([#1974](https://github.com/crevissepartners/projmux/issues/1974)) ([4bb67ca](https://github.com/crevissepartners/projmux/commit/4bb67ca8bd73fe6f91285b0ce7ffad3794b527a1))
* **cli:** quote values the same way in every printed command ([#1948](https://github.com/crevissepartners/projmux/issues/1948)) ([a8299ff](https://github.com/crevissepartners/projmux/commit/a8299ff950b5b97c024f8e6c0ed6842a9674c2bc))
* **config:** stop a FIFO profile or instructions file from blocking reads ([#1943](https://github.com/crevissepartners/projmux/issues/1943)) ([7b67b42](https://github.com/crevissepartners/projmux/commit/7b67b426f2367a8eab95b2f1ad7985f0837446b6))
* **delete:** quote the socket in the delete commands a refusal names ([#1939](https://github.com/crevissepartners/projmux/issues/1939)) ([afd163b](https://github.com/crevissepartners/projmux/commit/afd163bb2c1cd7aaa4bd54e3e1082dffe12b47ef))
* **link-rules:** refuse a rules file that is not a regular file before opening it ([7c55576](https://github.com/crevissepartners/projmux/commit/7c555765f1d1063355e56b1d66f36ec4484ad527))
* **link-rules:** stop a FIFO rules file from blocking reads and Agent creation ([#1940](https://github.com/crevissepartners/projmux/issues/1940)) ([7c55576](https://github.com/crevissepartners/projmux/commit/7c555765f1d1063355e56b1d66f36ec4484ad527))
* **process:** distinguish invalid Antigravity answers from stale questions ([#2001](https://github.com/crevissepartners/projmux/issues/2001)) ([abd8a92](https://github.com/crevissepartners/projmux/commit/abd8a921e6139bd25619cca40d4e855366244cad))
* **processhost:** align Antigravity settings reads and relaunch guidance ([#1968](https://github.com/crevissepartners/projmux/issues/1968)) ([e9eb9d2](https://github.com/crevissepartners/projmux/commit/e9eb9d2159a85c63f672e5f94f9a3d0ec0002584))
* **processhost:** cancel unanswerable Antigravity permission requests ([#1979](https://github.com/crevissepartners/projmux/issues/1979)) ([2759c3f](https://github.com/crevissepartners/projmux/commit/2759c3fc6bbce2cb5f7a1ec10268d049ef9c5897))
* **processhost:** drain ACP updates during image steering writes ([#1975](https://github.com/crevissepartners/projmux/issues/1975)) ([80ef8e9](https://github.com/crevissepartners/projmux/commit/80ef8e995f3bf9b2f1bf25957e30bc4cebe1558f))
* **processhost:** drain Antigravity output during text and control writes ([#1991](https://github.com/crevissepartners/projmux/issues/1991)) ([80b561d](https://github.com/crevissepartners/projmux/commit/80b561dc9ab1df7c3ee42ade79f23830ced5d001))
* **processhost:** honor Antigravity profile model and effort for ACP ([#1964](https://github.com/crevissepartners/projmux/issues/1964)) ([a47d39e](https://github.com/crevissepartners/projmux/commit/a47d39e2f1c58c1e13b2461ca1acb0ca863d9bac))
* **processhost:** keep Antigravity permission replies within the control frame limit ([#1986](https://github.com/crevissepartners/projmux/issues/1986)) ([f8041a1](https://github.com/crevissepartners/projmux/commit/f8041a125dcf8ae6e8ca71b9b385239dbee2de96))
* **processhost:** order Antigravity permission admission and cancellation around prompt writes ([#1988](https://github.com/crevissepartners/projmux/issues/1988)) ([f3e6602](https://github.com/crevissepartners/projmux/commit/f3e66027c239e6cbf6399b5c710a109c7ce8d3ba))
* **sdk:** name only accepted recovery commands after a failed persona change ([#1934](https://github.com/crevissepartners/projmux/issues/1934)) ([7d4d51d](https://github.com/crevissepartners/projmux/commit/7d4d51d6fe37ebdd42ba95cfa0b7c1b58fe9d054))
* **sdk:** name only recovery commands the CLI accepts after a failed persona change ([7d4d51d](https://github.com/crevissepartners/projmux/commit/7d4d51d6fe37ebdd42ba95cfa0b7c1b58fe9d054))

## [0.20.0](https://github.com/crevissepartners/projmux/compare/v0.19.7...v0.20.0) (2026-12-28)


### ⚠ BREAKING CHANGES

* **agent:** `--dialogue-reply-only`, `projmux agent message qualify` and the matching `pkg/projmux` fields, function and refusal codes are removed.

### Features

* **agent:** remove the reply-only Claude mode ([#1921](https://github.com/crevissepartners/projmux/issues/1921)) ([548d56b](https://github.com/crevissepartners/projmux/commit/548d56b1ce27626ae69c3a234dda59b63c30be6f))
* **sdk:** relaunch by tmux socket name and read which Agent ran a command ([#1923](https://github.com/crevissepartners/projmux/issues/1923)) ([4480088](https://github.com/crevissepartners/projmux/commit/448008877c8f62a49a81e31a1e121e6feb87fcda))


### Bug Fixes

* **agent:** hold a Codex message whose route check decided nothing ([#1926](https://github.com/crevissepartners/projmux/issues/1926)) ([3759bc9](https://github.com/crevissepartners/projmux/commit/3759bc90c7deb3e138cd7ed501131d5a0a25da3d))
* **agent:** keep a process agent running when its approval file is unreadable ([#1929](https://github.com/crevissepartners/projmux/issues/1929)) ([6d6e648](https://github.com/crevissepartners/projmux/commit/6d6e648506f1ad8cb2bb8dcad7839261e99f6e2d))
* **agent:** keep a process agent running when its question file is unreadable ([#1925](https://github.com/crevissepartners/projmux/issues/1925)) ([05c546d](https://github.com/crevissepartners/projmux/commit/05c546ded2e9ce7a3f7e95d48a1b5d118069add4))
* **agent:** keep a sender awake while its message is held ([#1928](https://github.com/crevissepartners/projmux/issues/1928)) ([23741c5](https://github.com/crevissepartners/projmux/commit/23741c52481fff13db1fa67db2a3a67a0085a392))
* **agent:** let a detached owner name itself only after its launcher ended ([#1924](https://github.com/crevissepartners/projmux/issues/1924)) ([c947e58](https://github.com/crevissepartners/projmux/commit/c947e58f80f98a65c6c17290f1fc82c2f283aaf3))
* **agent:** send why a detached owner ended after it named itself ([#1930](https://github.com/crevissepartners/projmux/issues/1930)) ([3e312d8](https://github.com/crevissepartners/projmux/commit/3e312d83af56ab75a40b64cc420d1b4a0f575d3c))
* **diagnostics:** stop reporting healthy ends and windowless projects as errors ([#1927](https://github.com/crevissepartners/projmux/issues/1927)) ([4ec8115](https://github.com/crevissepartners/projmux/commit/4ec8115de2e60b5e9982efa7c42356bf2cdf3b16))
* **sdk:** name only recovery commands the CLI accepts after a failed relaunch ([#1931](https://github.com/crevissepartners/projmux/issues/1931)) ([e8bbe40](https://github.com/crevissepartners/projmux/commit/e8bbe406b79278e136839425e44e8f95eb0b0bec))
* **sdk:** name window-intent agents and recognize missing and damaged reads ([#1918](https://github.com/crevissepartners/projmux/issues/1918)) ([9d9e36d](https://github.com/crevissepartners/projmux/commit/9d9e36d7c474c7fa4c066ba8441b36515d7966d3))

## [0.19.7](https://github.com/crevissepartners/projmux/compare/v0.19.6...v0.19.7) (2026-12-28)


### Features

* **agent:** detach agent relaunch by default when the default host is process ([#1916](https://github.com/crevissepartners/projmux/issues/1916)) ([a4e4852](https://github.com/crevissepartners/projmux/commit/a4e485289820042a2eeeba5a49c29059d741dc56))
* **profile:** create a Default Agent profile on a first install ([#1915](https://github.com/crevissepartners/projmux/issues/1915)) ([1ff1bcc](https://github.com/crevissepartners/projmux/commit/1ff1bcc6fca94e946db698fcc05eca8532af7b4d))


### Bug Fixes

* **agent:** ask a late Claude helper once more instead of ending the message ([#1914](https://github.com/crevissepartners/projmux/issues/1914)) ([70c71f8](https://github.com/crevissepartners/projmux/commit/70c71f803b87d469979978c843d425e04cca243b))
* **agent:** report a healthy process Claude as available in agent capabilities ([#1911](https://github.com/crevissepartners/projmux/issues/1911)) ([bf4f422](https://github.com/crevissepartners/projmux/commit/bf4f422136ad949f9bf5b20a45ff5691a62c6e4e))
* **agent:** stop, delete and unregister agents whose guard process is gone or still running ([#1913](https://github.com/crevissepartners/projmux/issues/1913)) ([37d1e1a](https://github.com/crevissepartners/projmux/commit/37d1e1aa075c00277d45fab608e20774c97ca338))

## [0.19.6](https://github.com/crevissepartners/projmux/compare/v0.19.5...v0.19.6) (2026-12-27)


### Features

* **agent:** add the small program that waits for an idle Claude Agent ([#1907](https://github.com/crevissepartners/projmux/issues/1907)) ([668a97b](https://github.com/crevissepartners/projmux/commit/668a97ba497b048f22acfeef071cd4939c403ed5))
* **agent:** hand an idle Claude helper's sockets to a small program ([dae3a52](https://github.com/crevissepartners/projmux/commit/dae3a52d8b9828b39a3d0b6ba6201b5eb086cdea))
* **agent:** hand an idle Claude helper's sockets to a small program ([a54f8ec](https://github.com/crevissepartners/projmux/commit/a54f8ec42667f54e87537d0e71bcbe6fcd5454e6))
* **agent:** let a small program hold an idle Claude helper (experimental) ([#1906](https://github.com/crevissepartners/projmux/issues/1906)) ([a54f8ec](https://github.com/crevissepartners/projmux/commit/a54f8ec42667f54e87537d0e71bcbe6fcd5454e6))
* **agent:** serve and end a Claude registration from another process ([#1902](https://github.com/crevissepartners/projmux/issues/1902)) ([9ae5252](https://github.com/crevissepartners/projmux/commit/9ae5252a29048ed4ca565436a03480c17b86483a))
* **install:** ship the experimental small idle helper on Linux ([#1903](https://github.com/crevissepartners/projmux/issues/1903)) ([dae3a52](https://github.com/crevissepartners/projmux/commit/dae3a52d8b9828b39a3d0b6ba6201b5eb086cdea))


### Bug Fixes

* **agent:** keep held messages when waking an Agent fails ([#1908](https://github.com/crevissepartners/projmux/issues/1908)) ([d3a2931](https://github.com/crevissepartners/projmux/commit/d3a29319d60220c5acc7dbbf8663d136ca5ca10d))

## [0.19.5](https://github.com/crevissepartners/projmux/compare/v0.19.4...v0.19.5) (2026-12-27)


### Features

* **agent:** put an idle Codex Agent to sleep ([#1895](https://github.com/crevissepartners/projmux/issues/1895)) ([74bd67d](https://github.com/crevissepartners/projmux/commit/74bd67db0a4b31135606bbee4aebf8dbf5a29788))
* **agent:** report what keeps a Codex Agent from sleeping ([#1890](https://github.com/crevissepartners/projmux/issues/1890)) ([d0fffb5](https://github.com/crevissepartners/projmux/commit/d0fffb57a7a08b96658733375a1628463c2936ad))
* **agent:** take a person's input for a waiting Codex Agent ([#1891](https://github.com/crevissepartners/projmux/issues/1891)) ([80a42d8](https://github.com/crevissepartners/projmux/commit/80a42d80678641070361958809b4e921c6c6b93f))


### Bug Fixes

* **agent:** deliver messages held behind a waiting Claude Agent's first input ([#1899](https://github.com/crevissepartners/projmux/issues/1899)) ([c970220](https://github.com/crevissepartners/projmux/commit/c97022056be37cd795c64a206a6be4890b636dac))
* **agent:** keep a Codex Agent running when it spawns an agent ([#1887](https://github.com/crevissepartners/projmux/issues/1887)) ([9a6d7b6](https://github.com/crevissepartners/projmux/commit/9a6d7b6763359023278ee5ef69262d2d5755406b))
* **agent:** keep a lease helper connection open until its asker has looked ([#1894](https://github.com/crevissepartners/projmux/issues/1894)) ([4f2a2bb](https://github.com/crevissepartners/projmux/commit/4f2a2bb45aa4f3b02e63056778492070dd3477a7))
* **agent:** keep a live Claude helper from reading as a different process on macOS ([#1886](https://github.com/crevissepartners/projmux/issues/1886)) ([83e91e3](https://github.com/crevissepartners/projmux/commit/83e91e3e2979b6d9855d15e6f9394c8c80c1ab4e))
* **agent:** make an Agent offline when its process host is gone ([#1900](https://github.com/crevissepartners/projmux/issues/1900)) ([c4dac7f](https://github.com/crevissepartners/projmux/commit/c4dac7fc9ff4765b77db8e0142d793291a333b42))

## [0.19.4](https://github.com/crevissepartners/projmux/compare/v0.19.3...v0.19.4) (2026-12-26)


### Features

* **agent:** add the idle Agent sleep setting and prune spent crons ([#1871](https://github.com/crevissepartners/projmux/issues/1871)) ([a29699b](https://github.com/crevissepartners/projmux/commit/a29699b0cecb5b8103f5cb62123a16f2cf98a3ff))
* **agent:** keep headless agents headless after their pane is deleted ([#1861](https://github.com/crevissepartners/projmux/issues/1861)) ([08dd35e](https://github.com/crevissepartners/projmux/commit/08dd35e8a6e901c026321597a96940827a241cbd))
* **agent:** let resume and relaunch end a sleeping Agent's claim ([#1875](https://github.com/crevissepartners/projmux/issues/1875)) ([3e7e621](https://github.com/crevissepartners/projmux/commit/3e7e6213a3af49def5e04ca205678b67a33599be))
* **agent:** put an idle headless Claude agent to sleep ([#1873](https://github.com/crevissepartners/projmux/issues/1873)) ([b81be06](https://github.com/crevissepartners/projmux/commit/b81be069adbc8e63d78fc6680308315287f7c3de))
* **agent:** record which agent stopped, resumed, or relaunched another ([#1877](https://github.com/crevissepartners/projmux/issues/1877)) ([bf9e8bc](https://github.com/crevissepartners/projmux/commit/bf9e8bccaa2716c0f121dca3375f50a58575b973))
* **agent:** record why an agent was stopped, resumed, relaunched, or deleted ([#1882](https://github.com/crevissepartners/projmux/issues/1882)) ([963e6e4](https://github.com/crevissepartners/projmux/commit/963e6e4aa9133926fe92ccdbc445d3b92ef35aaa))
* **agent:** register a /goal input as a Codex goal and pause it on stop ([#1864](https://github.com/crevissepartners/projmux/issues/1864)) ([154c2d0](https://github.com/crevissepartners/projmux/commit/154c2d05df1d94a21c880ca56e4abc0cb218dcfe))
* **agent:** show what keeps a headless Claude agent from being put to sleep ([#1868](https://github.com/crevissepartners/projmux/issues/1868)) ([1584852](https://github.com/crevissepartners/projmux/commit/15848523bdc5ef069c84697591084b72d9a263a6))
* **sdk:** read agent deletion, termination, and lifecycle records ([#1878](https://github.com/crevissepartners/projmux/issues/1878)) ([11fc835](https://github.com/crevissepartners/projmux/commit/11fc835f4408a28b83a25dac4e709059aed5daef))


### Bug Fixes

* **agent:** do not record a late wake as refused ([#1872](https://github.com/crevissepartners/projmux/issues/1872)) ([81b7bbc](https://github.com/crevissepartners/projmux/commit/81b7bbcbe533b8b4aae5dc59fa04c27111bb603b))
* **agent:** keep a Claude registration helper through a passing check failure ([#1876](https://github.com/crevissepartners/projmux/issues/1876)) ([6856e69](https://github.com/crevissepartners/projmux/commit/6856e69e7c3a40e98de2a8e13f3cec80e0bce3a2))
* **agent:** keep a sleeping Agent resumable when a wake goes wrong ([#1874](https://github.com/crevissepartners/projmux/issues/1874)) ([2c91b93](https://github.com/crevissepartners/projmux/commit/2c91b93ca9a0813b6747ffc50620dbb1c50170cb))
* **agent:** let a waiting agent be woken by its own notices and question answers ([#1869](https://github.com/crevissepartners/projmux/issues/1869)) ([2cc43f1](https://github.com/crevissepartners/projmux/commit/2cc43f1992a5a5af382f2bc2bb09b2faf8a2bc36))
* **agent:** notify once when a Codex goal stops, not after every turn ([#1867](https://github.com/crevissepartners/projmux/issues/1867)) ([9776aed](https://github.com/crevissepartners/projmux/commit/9776aed131fa3028352a2fc4c0aaaf111492c791))
* **agent:** report a slow Claude helper as unanswered, not stale ([#1884](https://github.com/crevissepartners/projmux/issues/1884)) ([6190728](https://github.com/crevissepartners/projmux/commit/61907281c2e5cd3883ab950ec9e42c27a9e8b7f4))
* **agent:** say how to recover a Claude Agent whose registration helper ended ([#1880](https://github.com/crevissepartners/projmux/issues/1880)) ([2fab252](https://github.com/crevissepartners/projmux/commit/2fab2523cb7bd43f03890f3dde19e6e02c1254fb))
* **agent:** treat a waiting agent as asleep, not as stale ([#1870](https://github.com/crevissepartners/projmux/issues/1870)) ([d68ced5](https://github.com/crevissepartners/projmux/commit/d68ced5ee2e37062b667abecdbd6d6ff3be08964))


### Performance Improvements

* **agent:** let an idle process owner defer whole registry checks for up to ten seconds ([#1862](https://github.com/crevissepartners/projmux/issues/1862)) ([cfada2c](https://github.com/crevissepartners/projmux/commit/cfada2c0705cc8f64534ee9ab7ad6e592955edf7))

## [0.19.3](https://github.com/crevissepartners/projmux/compare/v0.19.2...v0.19.3) (2026-12-24)


### Features

* **sdk:** let StartTurn hand a first input to a waiting Claude claim ([#1860](https://github.com/crevissepartners/projmux/issues/1860)) ([0beccf3](https://github.com/crevissepartners/projmux/commit/0beccf3eb5165816d1e05a0df005730cb620171e))


### Performance Improvements

* **agent:** decode the registry in an idle helper only when its own records change ([#1859](https://github.com/crevissepartners/projmux/issues/1859)) ([8f61be5](https://github.com/crevissepartners/projmux/commit/8f61be5710ef318c5e3ad461e0db580ca5aed198))
* **agent:** reuse the decoded registry while a message is delivered ([#1856](https://github.com/crevissepartners/projmux/issues/1856)) ([ee36571](https://github.com/crevissepartners/projmux/commit/ee365716c5702ccb7a85b101e7960ccbd9e02554))

## [0.19.2](https://github.com/crevissepartners/projmux/compare/v0.19.1...v0.19.2) (2026-12-24)


### Bug Fixes

* **agent:** let a process Claude answer a message its previous helper received ([#1855](https://github.com/crevissepartners/projmux/issues/1855)) ([cc242fc](https://github.com/crevissepartners/projmux/commit/cc242fc4808686eda915f0a36cad8ea04aae6cac))
* **metadata:** reclaim an empty registry lock marker left by a killed writer ([#1852](https://github.com/crevissepartners/projmux/issues/1852)) ([e61889a](https://github.com/crevissepartners/projmux/commit/e61889aa086b92a75a96a777fb493ddea3f0e4d3))


### Performance Improvements

* **attention:** write the process attention store only when it changes ([#1854](https://github.com/crevissepartners/projmux/issues/1854)) ([507e137](https://github.com/crevissepartners/projmux/commit/507e1373f51b8e9877b18244897c81afea2f0739))
* **registry:** reuse the decoded registry while its bytes are unchanged ([#1851](https://github.com/crevissepartners/projmux/issues/1851)) ([a31925a](https://github.com/crevissepartners/projmux/commit/a31925a088b0a52f8a0643d797cc649a2d7e5363))

## [0.19.1](https://github.com/crevissepartners/projmux/compare/v0.19.0...v0.19.1) (2026-12-23)


### Features

* **sdk:** read process hosts through the shared registry reader ([#1850](https://github.com/crevissepartners/projmux/issues/1850)) ([b9b3e9b](https://github.com/crevissepartners/projmux/commit/b9b3e9b524b79b3e50c37db4b58c72c972bdf285))
* **sdk:** share one registry read across agent question and approval reads ([#1848](https://github.com/crevissepartners/projmux/issues/1848)) ([eb782c1](https://github.com/crevissepartners/projmux/commit/eb782c10f44ad80d1f2bce5b2b709ecf158324f7))


### Bug Fixes

* **doctor:** stop reporting restorable Agent-only Windows as skipped ([#1841](https://github.com/crevissepartners/projmux/issues/1841)) ([6f683f5](https://github.com/crevissepartners/projmux/commit/6f683f51416a0759f47504a8c78e57a14f61475c))
* **npm:** preserve Claude registration hook parent ([#1837](https://github.com/crevissepartners/projmux/issues/1837)) ([cb60049](https://github.com/crevissepartners/projmux/commit/cb600495e62febef4d0beebcbce39fadca17669b))
* **questions:** keep secret answers out of the saved question list ([#1842](https://github.com/crevissepartners/projmux/issues/1842)) ([6fa22ef](https://github.com/crevissepartners/projmux/commit/6fa22efc3d613e155abf6b7d1819bfec8883f334))
* **runtime:** refuse process stop when the binding belongs to another agent ([#1840](https://github.com/crevissepartners/projmux/issues/1840)) ([713fa84](https://github.com/crevissepartners/projmux/commit/713fa843653162e8c982f87e7776bbcc471fcb82))
* **supervise:** do not journal a clean Pane exit as an error ([#1839](https://github.com/crevissepartners/projmux/issues/1839)) ([e61d045](https://github.com/crevissepartners/projmux/commit/e61d045b3b58b6701fc0d270b43132904fe863e9))

## [0.19.0](https://github.com/crevissepartners/projmux/compare/v0.18.0...v0.19.0) (2026-12-12)


### ⚠ BREAKING CHANGES

* **sdk:** removed Client.PrepareAgentResume and Client.ValidateAgentResumePreparation. Also removed core.PrepareAgentResumeRequest, core.PrepareAgentResumeResult, core.ValidateAgentResumePreparationRequest, CodeResumePreparationStale, and the Preparation field from core.ResumeAgentRequest and core.ResumeAgentResult. The core.AgentResumePreparation type remains available ([#1785](https://github.com/crevissepartners/projmux/issues/1785))
* **sdk:** remove the public SDK wrappers Client.MessageArchiveFiles, ResolveProjectLabelLink, SettingsDirectories and SettingsInputPaths that have no CLI command ([#1756](https://github.com/crevissepartners/projmux/issues/1756)); two other wrappers removed by the same change, MatchesProcessWait and Client.ReadRegistryFileIdentity, are restored in this release

### Features

* **agent:** preview whether a process Agent can resume with agent resume --dry-run ([#1781](https://github.com/crevissepartners/projmux/issues/1781)) ([eefd1c1](https://github.com/crevissepartners/projmux/commit/eefd1c1100baf520b702d93ac2700a75f30f7837))
* **cli:** queue operator messages until an approving client approves them ([#1791](https://github.com/crevissepartners/projmux/issues/1791)) ([c708aba](https://github.com/crevissepartners/projmux/commit/c708aba86d5b8b19e22eae7249c6f13299226708))
* **process:** let a detached owner serve bounded events to readers ([#1694](https://github.com/crevissepartners/projmux/issues/1694)) ([8eb9d02](https://github.com/crevissepartners/projmux/commit/8eb9d02495a010022b8f3c051a18f866436a1d56))
* **sdk:** accept an app socket name in DeleteRequest so a delete plans without a running tmux server ([#1763](https://github.com/crevissepartners/projmux/issues/1763)) ([d341ef2](https://github.com/crevissepartners/projmux/commit/d341ef2c23aead1169e3aab64b97955eacf3ee00))
* **sdk:** check and look up a prepared Registry snapshot ([#1725](https://github.com/crevissepartners/projmux/issues/1725)) ([74f2142](https://github.com/crevissepartners/projmux/commit/74f21422002c673becd1e5af21cef7cdaa23e568))
* **sdk:** check the shape of a Claude approval request id ([#1749](https://github.com/crevissepartners/projmux/issues/1749)) ([ca6aaf8](https://github.com/crevissepartners/projmux/commit/ca6aaf8fed56139a95cbbbfea73389810c815c85))
* **sdk:** declare, admit and clone process evidence from the public SDK ([#1752](https://github.com/crevissepartners/projmux/issues/1752)) ([72a198e](https://github.com/crevissepartners/projmux/commit/72a198e879464f03bedbbbe7b89e0aeba9995b19))
* **sdk:** delete an offline Agent of a process Window and match CLI refusals for mixed delete plans ([#1760](https://github.com/crevissepartners/projmux/issues/1760)) ([7585f62](https://github.com/crevissepartners/projmux/commit/7585f625b604ed524cd4a463d60bb22b102606a6))
* **sdk:** delete process Windows and Panes ([#1707](https://github.com/crevissepartners/projmux/issues/1707)) ([06248a9](https://github.com/crevissepartners/projmux/commit/06248a9fdb2d782c30a105190ff366991c688aa3))
* **sdk:** export process refusal codes, the process observation read limit and app socket names ([#1766](https://github.com/crevissepartners/projmux/issues/1766)) ([299243b](https://github.com/crevissepartners/projmux/commit/299243b475cab2ddc8331c3c882c66996c721daa))
* **sdk:** expose agent annotation keys, the registry api version, the reply-only check and the notify file name ([#1716](https://github.com/crevissepartners/projmux/issues/1716)) ([e460ee1](https://github.com/crevissepartners/projmux/commit/e460ee1deca5165d837da517b48f67c3f76231eb))
* **sdk:** expose config file path getters and the default codex model reader ([#1718](https://github.com/crevissepartners/projmux/issues/1718)) ([7cb6ea0](https://github.com/crevissepartners/projmux/commit/7cb6ea069db29512a5c305d3e9a199ce595c367b))
* **sdk:** expose persona restart refusal reason ([#1801](https://github.com/crevissepartners/projmux/issues/1801)) ([4aacb56](https://github.com/crevissepartners/projmux/commit/4aacb56134353b1ea757ad0bb6127454275eb597))
* **sdk:** expose profile reasons and usage display helpers ([#1820](https://github.com/crevissepartners/projmux/issues/1820)) ([60d4cd7](https://github.com/crevissepartners/projmux/commit/60d4cd778cf846fb952919a2f2111d0492827490))
* **sdk:** expose statusbar visibility values, the unlimited question window, codex policy mismatch and usage error checks ([#1714](https://github.com/crevissepartners/projmux/issues/1714)) ([824fc6d](https://github.com/crevissepartners/projmux/commit/824fc6df310619b03e2e94215880c0c6fa90e7d8))
* **sdk:** expose the agent message payload byte limit ([#1737](https://github.com/crevissepartners/projmux/issues/1737)) ([3ee16b9](https://github.com/crevissepartners/projmux/commit/3ee16b9cbb775b60c2b5008ab09f78219ac9fc06))
* **sdk:** expose the CLI usage block writer ([#1739](https://github.com/crevissepartners/projmux/issues/1739)) ([7c993e3](https://github.com/crevissepartners/projmux/commit/7c993e3886a701a10a72271f10240448791b5bb4))
* **sdk:** expose the label condition parser and the prepared Agent label lookup ([#1733](https://github.com/crevissepartners/projmux/issues/1733)) ([fc52a85](https://github.com/crevissepartners/projmux/commit/fc52a85bb6e0097eb3b8cd5410359e207d26e944))
* **sdk:** expose the owner-private unix socket listener ([#1735](https://github.com/crevissepartners/projmux/issues/1735)) ([ebb1e0d](https://github.com/crevissepartners/projmux/commit/ebb1e0ded1d7200058ddf58dc625dbbc497a3382))
* **sdk:** expose the profile size limit, the out-of-scope profile code, message origin and digest, and the process wait match ([#1734](https://github.com/crevissepartners/projmux/issues/1734)) ([5f41962](https://github.com/crevissepartners/projmux/commit/5f41962cf27c5348bb67afd764a4beafb0b5e8b6))
* **sdk:** expose the usage HUD provider capabilities and model label ([#1732](https://github.com/crevissepartners/projmux/issues/1732)) ([52edaa2](https://github.com/crevissepartners/projmux/commit/52edaa207a8f0b0f737115cb34f013f6bbda6098))
* **sdk:** find a process Agent's Pane from a prepared snapshot ([#1745](https://github.com/crevissepartners/projmux/issues/1745)) ([edb8705](https://github.com/crevissepartners/projmux/commit/edb8705f2f34917f96c6284ade81a99409439009))
* **sdk:** judge process agent exact wait and process identity validity ([#1797](https://github.com/crevissepartners/projmux/issues/1797)) ([4fadcac](https://github.com/crevissepartners/projmux/commit/4fadcac9bcb7b6cb2299426f56f5624561e67974))
* **sdk:** judge process Agent turn input size and conversation identity through the SDK ([#1789](https://github.com/crevissepartners/projmux/issues/1789)) ([836fedd](https://github.com/crevissepartners/projmux/commit/836feddaa90f490649c0d0047e249d5bb905bd3f))
* **sdk:** let process ResumeAgent require or refuse a host-lost resume ([#1731](https://github.com/crevissepartners/projmux/issues/1731)) ([90493fa](https://github.com/crevissepartners/projmux/commit/90493fae04d505d68d4f113142694bda3ad49a70))
* **sdk:** list agent and project sessions from a prepared registry snapshot ([#1720](https://github.com/crevissepartners/projmux/issues/1720)) ([30071b1](https://github.com/crevissepartners/projmux/commit/30071b14fa42db4e52d2c507eb5ecffcfdc5baeb))
* **sdk:** list resume candidates and resume one in a new Window from an intent ([#1692](https://github.com/crevissepartners/projmux/issues/1692)) ([51c67ce](https://github.com/crevissepartners/projmux/commit/51c67ce3fc2c0b4dc8ea1c2a5a8d896111fad85d))
* **sdk:** list the settings-visible agent providers ([#1723](https://github.com/crevissepartners/projmux/issues/1723)) ([36bb207](https://github.com/crevissepartners/projmux/commit/36bb20715ac825aaa974d37e0e2dd171dfc22d12))
* **sdk:** mark a process Agent's owner only while its activation is current ([#1708](https://github.com/crevissepartners/projmux/issues/1708)) ([13698c3](https://github.com/crevissepartners/projmux/commit/13698c3723e146d82cc71a9073e8ec22db66595a))
* **sdk:** opt a process relaunch into host-lost recovery ([#1709](https://github.com/crevissepartners/projmux/issues/1709)) ([c970f59](https://github.com/crevissepartners/projmux/commit/c970f59f5d58b8e879aad1395f6127f304970be6))
* **sdk:** preview process Agent resume and stop from a prepared snapshot ([#1790](https://github.com/crevissepartners/projmux/issues/1790)) ([3ee16e0](https://github.com/crevissepartners/projmux/commit/3ee16e0703e73944026a3680a00bb95eaf18e748))
* **sdk:** project agents from a prepared registry snapshot without a json round trip ([#1795](https://github.com/crevissepartners/projmux/issues/1795)) ([e55ea6b](https://github.com/crevissepartners/projmux/commit/e55ea6b4a129a3bc12e8053c92c2db7f26b0852c))
* **sdk:** read a process Agent's host-lost verdict from a prepared Registry snapshot ([#1721](https://github.com/crevissepartners/projmux/issues/1721)) ([e07c052](https://github.com/crevissepartners/projmux/commit/e07c05288594ac7de837bf4429498416691af1c9))
* **sdk:** read an Agent's relaunch host from a prepared snapshot ([#1744](https://github.com/crevissepartners/projmux/issues/1744)) ([95508ce](https://github.com/crevissepartners/projmux/commit/95508ce2e4ef07b238cad3fd8ac30a26fc8d5703))
* **sdk:** read Claude hook state per event, stored questions and the link rules directory through the SDK ([#1787](https://github.com/crevissepartners/projmux/issues/1787)) ([927b6d0](https://github.com/crevissepartners/projmux/commit/927b6d0fb3fdc1c1a68ed7d0fab0f244424cbc87))
* **sdk:** read every Agent's process attention in one call ([#1701](https://github.com/crevissepartners/projmux/issues/1701)) ([493d59e](https://github.com/crevissepartners/projmux/commit/493d59e2697a007d07abe3e8b5f314793bfbae67))
* **sdk:** read headless Agent process state and events ([#1695](https://github.com/crevissepartners/projmux/issues/1695)) ([1c38938](https://github.com/crevissepartners/projmux/commit/1c38938f188aa7d192dcea0832c913b119ff7eb5))
* **sdk:** read refusal cause tokens, process delete details and resource error kinds without changing refusals ([#1792](https://github.com/crevissepartners/projmux/issues/1792)) ([f6299be](https://github.com/crevissepartners/projmux/commit/f6299be15842f0247a83901d5f5942f467f9f633))
* **sdk:** read resource views from a prepared Registry snapshot and expose the process Wait match ([#1776](https://github.com/crevissepartners/projmux/issues/1776)) ([76ccb1a](https://github.com/crevissepartners/projmux/commit/76ccb1a6559e8721a20b285310e26ef7137199f9))
* **sdk:** read the calling process ancestry ([#1741](https://github.com/crevissepartners/projmux/issues/1741)) ([ed8d36c](https://github.com/crevissepartners/projmux/commit/ed8d36c50ff7750443d15234f39e91276b9fd34a))
* **sdk:** read the delete cascade of a resource from a prepared snapshot ([#1743](https://github.com/crevissepartners/projmux/issues/1743)) ([680c411](https://github.com/crevissepartners/projmux/commit/680c411f729e87719d2dd6f4b11217949351ec17))
* **sdk:** read the history and last termination of a host-lost candidate ([#1751](https://github.com/crevissepartners/projmux/issues/1751)) ([bcfd0d1](https://github.com/crevissepartners/projmux/commit/bcfd0d11ccad3612ab5805d4259fab95351dae93))
* **sdk:** read the registry file identity, a damaged registry, its path and deferred claim states in one read ([#1793](https://github.com/crevissepartners/projmux/issues/1793)) ([ec0f31b](https://github.com/crevissepartners/projmux/commit/ec0f31bfd57ee5de4bc77c80f6df65cc43afd2c8))
* **sdk:** read the split start source, tmux socket path and first-input claim state ([#1770](https://github.com/crevissepartners/projmux/issues/1770)) ([97d7201](https://github.com/crevissepartners/projmux/commit/97d720153d3ed3b6c3c4b7d473623c8b5242b8e9))
* **sdk:** read the tmux mirror of the active pane ([#1740](https://github.com/crevissepartners/projmux/issues/1740)) ([b0f11c4](https://github.com/crevissepartners/projmux/commit/b0f11c4994f77ff391dc682bc2c63a9cf9e8c200))
* **sdk:** read the usage display the status bar shows through the SDK ([#1788](https://github.com/crevissepartners/projmux/issues/1788)) ([34c1869](https://github.com/crevissepartners/projmux/commit/34c186969f94bafc662dd43d1d837506b6432dcc))
* **sdk:** record the operator client as the creator of a reserved process agent ([#1724](https://github.com/crevissepartners/projmux/issues/1724)) ([f118fde](https://github.com/crevissepartners/projmux/commit/f118fde97ba04a192892113946aba3bbff961136))
* **sdk:** refresh due usage with the status line throttle and report failures ([#1773](https://github.com/crevissepartners/projmux/issues/1773)) ([30fe5d4](https://github.com/crevissepartners/projmux/commit/30fe5d4592bfe5b1f825a967a75702b87f81f06f))
* **sdk:** refresh provider usage and append usage history through the public client ([#1764](https://github.com/crevissepartners/projmux/issues/1764)) ([5b365c4](https://github.com/crevissepartners/projmux/commit/5b365c42962ab8d063779469791906b114024cfc))
* **sdk:** refuse a malformed Claude approval request id before any effect ([#1736](https://github.com/crevissepartners/projmux/issues/1736)) ([3f290b7](https://github.com/crevissepartners/projmux/commit/3f290b70ec870e135b53e45508079ff8393115b6))
* **sdk:** report a failed process post-create hook with its own refusal code ([#1722](https://github.com/crevissepartners/projmux/issues/1722)) ([0f9a8c7](https://github.com/crevissepartners/projmux/commit/0f9a8c7596dbdbaea564fef034cf61d9a889fa16))
* **sdk:** report the rejected setting field and reason in SetConfig refusals ([#1769](https://github.com/crevissepartners/projmux/issues/1769)) ([b01eeff](https://github.com/crevissepartners/projmux/commit/b01eeff5c1b0f909380c6eb5a078f720d32a020b))
* **sdk:** report the settings application from a prepared resume ([#1713](https://github.com/crevissepartners/projmux/issues/1713)) ([6470c14](https://github.com/crevissepartners/projmux/commit/6470c14794176b889cb5a491d7cd8da714d0a15f))
* **sdk:** report the settings application from a resumed Agent ([#1711](https://github.com/crevissepartners/projmux/issues/1711)) ([96f68c5](https://github.com/crevissepartners/projmux/commit/96f68c56c3dd66ba96570f22a15acc6d5ac6f69f))
* **sdk:** report when a process agent is compacting its context ([#1798](https://github.com/crevissepartners/projmux/issues/1798)) ([8f1de3e](https://github.com/crevissepartners/projmux/commit/8f1de3ecbada7953e8bba2ee79f4b5358bffa281))
* **sdk:** report why a process owner is gone and whether its turn can be interrupted ([#1698](https://github.com/crevissepartners/projmux/issues/1698)) ([355836d](https://github.com/crevissepartners/projmux/commit/355836d850f597a259f0d8731dfd37b956b5ce25))
* **sdk:** reserve a process Agent without starting it ([#1704](https://github.com/crevissepartners/projmux/issues/1704)) ([372171b](https://github.com/crevissepartners/projmux/commit/372171b44eaa24352ab74f17b87ddf79a0298209))
* **sdk:** resolve the process Agent from a caller ancestry ([#1742](https://github.com/crevissepartners/projmux/issues/1742)) ([04d59d9](https://github.com/crevissepartners/projmux/commit/04d59d9d661fbc34aee976760d73f57b0908b664))
* **sdk:** resume a Codex app-server conversation in a new Window from an intent ([#1693](https://github.com/crevissepartners/projmux/issues/1693)) ([0e7dd46](https://github.com/crevissepartners/projmux/commit/0e7dd46c7517969b1645db6a8f5eca46b88d286e))
* **sdk:** resume a persona change on the app socket without a path ([#1761](https://github.com/crevissepartners/projmux/issues/1761)) ([017f493](https://github.com/crevissepartners/projmux/commit/017f4937b3c61b31caacd90a232805699bec142a))
* **sdk:** return the prepared proof and first-prompt answer from a process relaunch ([#1710](https://github.com/crevissepartners/projmux/issues/1710)) ([acff7f2](https://github.com/crevissepartners/projmux/commit/acff7f237df72ee7ce6f95346b1cf6356c6384fb))
* **sdk:** send operator coordination messages to a Claude Agent ([#1696](https://github.com/crevissepartners/projmux/issues/1696)) ([6a06ed5](https://github.com/crevissepartners/projmux/commit/6a06ed5930e6fd549437db844aee19d12aaf58fe))
* **sdk:** start a reserved process Agent ([#1705](https://github.com/crevissepartners/projmux/issues/1705)) ([ff19156](https://github.com/crevissepartners/projmux/commit/ff19156b487851a8f81a7d825ab08e94b3714af1))
* **sdk:** stop an exact observed process Agent ([#1802](https://github.com/crevissepartners/projmux/issues/1802)) ([76ba014](https://github.com/crevissepartners/projmux/commit/76ba014caec350698cb325c92c2ba043bb3cf6b3))
* **sdk:** subscribe to and publish notification queue changes ([#1771](https://github.com/crevissepartners/projmux/issues/1771)) ([a5a3dcb](https://github.com/crevissepartners/projmux/commit/a5a3dcb73b3b02d50fe09b9b2e0a700626b14f19))
* **sdk:** tell a not-prepared process resume apart from other execution failures ([#1750](https://github.com/crevissepartners/projmux/issues/1750)) ([c724bcb](https://github.com/crevissepartners/projmux/commit/c724bcbffaad254f93a9f6c82a4b7a5979be7fee))
* **sdk:** validate a prepared resume against a prepared Registry snapshot ([#1719](https://github.com/crevissepartners/projmux/issues/1719)) ([5397259](https://github.com/crevissepartners/projmux/commit/53972598a1ca7c671f8669f5101653518e7f2460))
* **skills:** list and show provider skills through the SDK and CLI ([#1782](https://github.com/crevissepartners/projmux/issues/1782)) ([0c3ae71](https://github.com/crevissepartners/projmux/commit/0c3ae71d08aa651440399edf10c89c7365e8e017))
* **skills:** preview, write and delete provider skills through the SDK and CLI ([#1783](https://github.com/crevissepartners/projmux/issues/1783)) ([a99bade](https://github.com/crevissepartners/projmux/commit/a99bade50d2b2f5df3b9ed1f1467b2c4b52c709f))


### Bug Fixes

* **approvals:** redact unknown control refusal details ([#1803](https://github.com/crevissepartners/projmux/issues/1803)) ([d8eb432](https://github.com/crevissepartners/projmux/commit/d8eb43214f657d5210cfe32226a7be0aa05588be))
* **ci:** stabilize Darwin Codex race verification ([#1804](https://github.com/crevissepartners/projmux/issues/1804)) ([3b08df7](https://github.com/crevissepartners/projmux/commit/3b08df770e6978264e142be174138e7f4618269b))
* **codex:** ignore late turn notifications in process hosts ([#1812](https://github.com/crevissepartners/projmux/issues/1812)) ([23ed3c2](https://github.com/crevissepartners/projmux/commit/23ed3c2ec268603956b55f6f8d099b9e275e6c41))
* **delete:** stop process Agents when deleting a Window ([#1762](https://github.com/crevissepartners/projmux/issues/1762)) ([1971ecc](https://github.com/crevissepartners/projmux/commit/1971ecc6f3d4ac4332e1b17ed8ae9d774d3e70b7))
* **deps:** update the Go toolchain to go1.26.11 for a standard library vulnerability ([#1755](https://github.com/crevissepartners/projmux/issues/1755)) ([1b1ad03](https://github.com/crevissepartners/projmux/commit/1b1ad0368db6775c68eb19069a24852208f9fcc1))
* **deps:** update the Go toolchain to go1.26.12 for standard library vulnerabilities ([#1827](https://github.com/crevissepartners/projmux/issues/1827)) ([925c0af](https://github.com/crevissepartners/projmux/commit/925c0af20580c2691253d92bd0d3203ea1007eaa))
* **hooks:** catch termination signals during hook startup ([#1810](https://github.com/crevissepartners/projmux/issues/1810)) ([df5c0da](https://github.com/crevissepartners/projmux/commit/df5c0da2263ba502c6600cdba1aa0d7080131478))
* **hooks:** clear a subagent's approval badge when projmux answers its permission request ([#1757](https://github.com/crevissepartners/projmux/issues/1757)) ([40660c8](https://github.com/crevissepartners/projmux/commit/40660c87795af7fab24ce3677bb4b27d6db8d35b))
* **notifications:** queue hook notifications from unmarked shell panes with exact pane identity ([#1758](https://github.com/crevissepartners/projmux/issues/1758)) ([1aaf51d](https://github.com/crevissepartners/projmux/commit/1aaf51d474a06d79f464e0d134774507b296b118))
* **notifications:** record in the hook log whether a notification was queued and why not ([#1759](https://github.com/crevissepartners/projmux/issues/1759)) ([ab843f9](https://github.com/crevissepartners/projmux/commit/ab843f9eb261c09862ce65562b099eab9938227c))
* **notifications:** use last_assistant_message for the Claude Stop notification body ([#1747](https://github.com/crevissepartners/projmux/issues/1747)) ([0e84242](https://github.com/crevissepartners/projmux/commit/0e8424232745683c8544ec32ffd654641df46f92))
* **process-host:** return detached resume refusals without waiting for cleanup ([#1815](https://github.com/crevissepartners/projmux/issues/1815)) ([e3bf7f4](https://github.com/crevissepartners/projmux/commit/e3bf7f4ea3ed4864c13654a333d40a4802d02ae8))
* **processhost:** keep a Claude Agent running when one output line exceeds the frame limit ([#1779](https://github.com/crevissepartners/projmux/issues/1779)) ([68b8b14](https://github.com/crevissepartners/projmux/commit/68b8b146d8b16ac9829dd192d542066e9e5846b1))
* **processhost:** record pending controls in a stable order ([#1729](https://github.com/crevissepartners/projmux/issues/1729)) ([a934d50](https://github.com/crevissepartners/projmux/commit/a934d50d4f7b13822eeb259666dd3e6b09f9102c))
* **profiles:** restore the unsupported provider option reason ([#1819](https://github.com/crevissepartners/projmux/issues/1819)) ([c1c6673](https://github.com/crevissepartners/projmux/commit/c1c6673b4a0abc12fdb1e4fbb506269328dd2713))
* **sdk:** delete a mixed Agent from the Registry only as the CLI does ([#1774](https://github.com/crevissepartners/projmux/issues/1774)) ([9c8abe9](https://github.com/crevissepartners/projmux/commit/9c8abe9e053d4f95362e114a10ad41094a577cfb))
* **sdk:** keep native Codex observer on its exact tmux server ([#1702](https://github.com/crevissepartners/projmux/issues/1702)) ([8692fa3](https://github.com/crevissepartners/projmux/commit/8692fa3aa1ea99d7b8ca76857747ef3c1fef5ddd))
* **sdk:** keep the tmux command in an Agent delete refusal as the CLI does ([#1767](https://github.com/crevissepartners/projmux/issues/1767)) ([db2d840](https://github.com/crevissepartners/projmux/commit/db2d84075f03c07aaaaf22be142c385fc93c53a8))
* **sdk:** keep which settings changed when a prepared resume is refused ([#1730](https://github.com/crevissepartners/projmux/issues/1730)) ([a340df9](https://github.com/crevissepartners/projmux/commit/a340df95f8ec5a9ebdec6a6ffedeafcc85c7b765))
* **sdk:** match CLI refusals for busy process steer and child-free deferred claims ([#1765](https://github.com/crevissepartners/projmux/issues/1765)) ([322b67f](https://github.com/crevissepartners/projmux/commit/322b67fe3a22a62e7b5132bcb915b385632bcfc1))
* **sdk:** resolve the exact tmux route before a Claude turn interrupt as the CLI does ([#1768](https://github.com/crevissepartners/projmux/issues/1768)) ([3c3343e](https://github.com/crevissepartners/projmux/commit/3c3343e8e1aa834c243c5ac037535d7d28eaa063))
* **sdk:** size sparse agent lists by their results and pin same-typed agent fields ([#1796](https://github.com/crevissepartners/projmux/issues/1796)) ([fb50935](https://github.com/crevissepartners/projmux/commit/fb509357976ddffa3c10d09ede7b443096a49c5d))
* **sdk:** stop a process Agent on a Registry that fails validation, as agent stop does ([#1784](https://github.com/crevissepartners/projmux/issues/1784)) ([7903017](https://github.com/crevissepartners/projmux/commit/790301726b1bf1b20ceaefb87a2a0cc85b4c7399))
* **test:** attribute unexpected provider guard invocations ([#1700](https://github.com/crevissepartners/projmux/issues/1700)) ([9c84a5b](https://github.com/crevissepartners/projmux/commit/9c84a5b397d13f0ffb8a2026da5271c3b887e47f))
* **test:** reap SDK fixture processes without sockets ([#1712](https://github.com/crevissepartners/projmux/issues/1712)) ([7f18fcf](https://github.com/crevissepartners/projmux/commit/7f18fcf748dbf17512014fb201513c7d4eac02a6))
* **tests:** wait for confirmed conversations in resume fixtures ([#1799](https://github.com/crevissepartners/projmux/issues/1799)) ([74563e1](https://github.com/crevissepartners/projmux/commit/74563e1d208b6ae41cd43ccf83fb0dea200a9b6e))
* **tmux:** enable the hyperlinks terminal feature in the generated tmux config ([#1748](https://github.com/crevissepartners/projmux/issues/1748)) ([a2e33f9](https://github.com/crevissepartners/projmux/commit/a2e33f9f88e70f7fe08aeda6e8795bf238a71b1b))


### Performance Improvements

* **sdk:** build the agent selector once for a batch deferred claim read ([#1794](https://github.com/crevissepartners/projmux/issues/1794)) ([ca38ddb](https://github.com/crevissepartners/projmux/commit/ca38ddb2731ad037d15ad91d7c80125926e2b7a7))


### Code Refactoring

* **sdk:** remove eight public SDK wrappers that have no CLI command ([#1756](https://github.com/crevissepartners/projmux/issues/1756)) ([bd144e6](https://github.com/crevissepartners/projmux/commit/bd144e6416316b0bbf0f1911b3fa4a71a51c4baa))
* **sdk:** remove six public SDK entrypoints that no consumer calls ([#1785](https://github.com/crevissepartners/projmux/issues/1785)) ([b10b83d](https://github.com/crevissepartners/projmux/commit/b10b83d2789ecd1ad0af430d214543a22a981f30))

## [0.18.0](https://github.com/crevissepartners/projmux/compare/v0.17.2...v0.18.0) (2026-10-28)


### ⚠ BREAKING CHANGES

* **agents:** deliver each question result as one compact message ([#1637](https://github.com/crevissepartners/projmux/issues/1637))

### Features

* **agents:** deliver each question result as one compact message ([#1637](https://github.com/crevissepartners/projmux/issues/1637)) ([23e7ce7](https://github.com/crevissepartners/projmux/commit/23e7ce7bcd4859b9d657fbf14d018fe06255a272))
* **agents:** mark an Agent whose process host died offline without resuming it ([#1667](https://github.com/crevissepartners/projmux/issues/1667)) ([f08eb00](https://github.com/crevissepartners/projmux/commit/f08eb00a5bfe97c728ce2c68fa4a1690aaa3ecce))
* **agents:** record explicit stop requests in process sessions ([#1686](https://github.com/crevissepartners/projmux/issues/1686)) ([5d1f2eb](https://github.com/crevissepartners/projmux/commit/5d1f2eb7f1facf0ac99cf230a16841d1177369a7))
* **agents:** refresh managed Codex base instructions on restart ([#1643](https://github.com/crevissepartners/projmux/issues/1643)) ([ae77ee8](https://github.com/crevissepartners/projmux/commit/ae77ee8bb2f046d31cadb7448a97a90833124462))
* **profiles:** recreate profiles with bounded original restoration ([#1622](https://github.com/crevissepartners/projmux/issues/1622)) ([4b138f0](https://github.com/crevissepartners/projmux/commit/4b138f03f3c6c08c9bc0c73bea7837d9fd751153))
* **sdk:** create a Window with a new Agent from one intent ([#1689](https://github.com/crevissepartners/projmux/issues/1689)) ([70d3abc](https://github.com/crevissepartners/projmux/commit/70d3abced0339dd149366520919f8fda2602f5dc))
* **sdk:** expose agent persona attach and detach ([#1627](https://github.com/crevissepartners/projmux/issues/1627)) ([5eb6a7e](https://github.com/crevissepartners/projmux/commit/5eb6a7e2597c417f5338fa64b79f82d5d127600d))
* **sdk:** expose agent protection label changes ([#1623](https://github.com/crevissepartners/projmux/issues/1623)) ([e6aa0df](https://github.com/crevissepartners/projmux/commit/e6aa0dfea32b83296600b36ed09ed6b9b6523f37))
* **sdk:** expose an effect-free registry snapshot ([#1630](https://github.com/crevissepartners/projmux/issues/1630)) ([3b626a3](https://github.com/crevissepartners/projmux/commit/3b626a38e3cb90f9e366beeb832454bab01b6c0b))
* **sdk:** expose cached Registry snapshots and graph overlays ([#1683](https://github.com/crevissepartners/projmux/issues/1683)) ([cb4c92c](https://github.com/crevissepartners/projmux/commit/cb4c92c420a0a4793f1d47f980b0bac152cd9bf4))
* **sdk:** expose display settings and identified link rule reads ([#1685](https://github.com/crevissepartners/projmux/issues/1685)) ([096547e](https://github.com/crevissepartners/projmux/commit/096547eb04938d115aa1b89a4e2f96ea9588616b))
* **sdk:** expose effect-free resource support information ([#1628](https://github.com/crevissepartners/projmux/issues/1628)) ([5397873](https://github.com/crevissepartners/projmux/commit/539787318d2c20b60a5582b16628e1f32ec04bd1))
* **sdk:** expose legacy AI split mode settings ([#1629](https://github.com/crevissepartners/projmux/issues/1629)) ([d69b50d](https://github.com/crevissepartners/projmux/commit/d69b50dfbe7776df53e593b43df5f7044b334bd6))
* **sdk:** expose link rule directory and input size limits ([#1687](https://github.com/crevissepartners/projmux/issues/1687)) ([7abb856](https://github.com/crevissepartners/projmux/commit/7abb856f0eee4cb06df0227f5590925759855aff))
* **sdk:** expose Pane runtime, process keys and classification helpers ([#1678](https://github.com/crevissepartners/projmux/issues/1678)) ([1e6a3de](https://github.com/crevissepartners/projmux/commit/1e6a3dec27c1fedb02e728066da9e47c68e99b77))
* **sdk:** expose prepared process agent resumes ([#1626](https://github.com/crevissepartners/projmux/issues/1626)) ([b148339](https://github.com/crevissepartners/projmux/commit/b148339a9bf95cec998b09b62b442205b67fe5c4))
* **sdk:** expose profile and persona directory paths ([#1632](https://github.com/crevissepartners/projmux/issues/1632)) ([948e2f2](https://github.com/crevissepartners/projmux/commit/948e2f22cda4de558681474c80331a074ff14878))
* **sdk:** expose pure profile name validation ([#1625](https://github.com/crevissepartners/projmux/issues/1625)) ([e7639d2](https://github.com/crevissepartners/projmux/commit/e7639d218e7c6aac134615aafdf8f232c2a8bac5))
* **sdk:** expose pure project label link resolution ([#1633](https://github.com/crevissepartners/projmux/issues/1633)) ([2d1a194](https://github.com/crevissepartners/projmux/commit/2d1a19455a4fc1f48a0d60c140947a44fec99bac))
* **sdk:** expose question sources and file-only approval reads ([#1620](https://github.com/crevissepartners/projmux/issues/1620)) ([70aa784](https://github.com/crevissepartners/projmux/commit/70aa784584e80f3604a74bcdc5957abefa8bf6d1))
* **sdk:** expose read-only agent message archives ([#1624](https://github.com/crevissepartners/projmux/issues/1624)) ([6925eb4](https://github.com/crevissepartners/projmux/commit/6925eb42c5bef4917a27ee72644b3ad69d42abce))
* **sdk:** expose side-effect-free config and state path resolution ([#1618](https://github.com/crevissepartners/projmux/issues/1618)) ([ea6dca6](https://github.com/crevissepartners/projmux/commit/ea6dca623979669c83f493c43752e3b5f2f60499))
* **sdk:** expose whole recorded session history ([#1635](https://github.com/crevissepartners/projmux/issues/1635)) ([8c96e79](https://github.com/crevissepartners/projmux/commit/8c96e79ca8682f0cc5ff0f03af6f78c7dad6e55a))
* **sdk:** observe one coherent resource graph with its Registry file identity ([#1660](https://github.com/crevissepartners/projmux/issues/1660)) ([98afcef](https://github.com/crevissepartners/projmux/commit/98afcefa7d2f950633f01f56847afa2aedbfd0f9))
* **sdk:** preflight an Agent's profile, instructions and model before its Window exists ([#1663](https://github.com/crevissepartners/projmux/issues/1663)) ([9a8a752](https://github.com/crevissepartners/projmux/commit/9a8a752665cc2d2bd8b3e73bc6aa2c9a766ec34c))
* **sdk:** prepare registry snapshots and resolve supplied graph inventory ([#1690](https://github.com/crevissepartners/projmux/issues/1690)) ([70a1d74](https://github.com/crevissepartners/projmux/commit/70a1d74e68d1d5b7a71576a281f8acbc44098392))
* **sdk:** preview and apply the Claude hook integration ([#1665](https://github.com/crevissepartners/projmux/issues/1665)) ([fb16739](https://github.com/crevissepartners/projmux/commit/fb16739d4ada33cdbe447d48a380ab6b4eb1049e))
* **sdk:** read Agent settings resolution without relaunch admission ([#1662](https://github.com/crevissepartners/projmux/issues/1662)) ([41fa343](https://github.com/crevissepartners/projmux/commit/41fa34328a829d50c11cb194469b092942a5644a))
* **sdk:** read central statusbar defaults with the legacy fallback ([#1650](https://github.com/crevissepartners/projmux/issues/1650)) ([2d0b0f2](https://github.com/crevissepartners/projmux/commit/2d0b0f2b30577a30f5a79c8ca9b1206338ecbe86))
* **sdk:** record an in-process operator creator from CreateAgent ([#1661](https://github.com/crevissepartners/projmux/issues/1661)) ([92ec373](https://github.com/crevissepartners/projmux/commit/92ec373682f215f83bf21a2002865d0de8d4b77b))
* **sdk:** report recorded model, effort and settings application from RelaunchAgent ([#1659](https://github.com/crevissepartners/projmux/issues/1659)) ([29fc466](https://github.com/crevissepartners/projmux/commit/29fc46639ba02b466c4545d0c24562d95be2efd0))
* **sdk:** report the owner chain of each delete target ([#1653](https://github.com/crevissepartners/projmux/issues/1653)) ([aacf844](https://github.com/crevissepartners/projmux/commit/aacf844dfb0edf6bda2af7d4004eaf066a7d1f39))
* **sdk:** save and apply the statusbar resources setting ([#1649](https://github.com/crevissepartners/projmux/issues/1649)) ([0e02143](https://github.com/crevissepartners/projmux/commit/0e021432231979dc513c8e1b7394674da3294b55))


### Bug Fixes

* **agents:** bound delivered-message reply protection per target ([f05dea3](https://github.com/crevissepartners/projmux/commit/f05dea35bb505a505308e5b3afc75e21a708265a))
* **agents:** explain both process retirement conditions in relaunch errors ([#1682](https://github.com/crevissepartners/projmux/issues/1682)) ([b929982](https://github.com/crevissepartners/projmux/commit/b929982c0e80cf2cefd0da82b8bede1ed9cfd853))
* **agents:** isolate process owner observation deadlines ([#1639](https://github.com/crevissepartners/projmux/issues/1639)) ([786389c](https://github.com/crevissepartners/projmux/commit/786389c395e84789eb0190517d4a4ed87e92bb0b))
* **agents:** keep one target's delivered messages from filling the message store ([#1638](https://github.com/crevissepartners/projmux/issues/1638)) ([f05dea3](https://github.com/crevissepartners/projmux/commit/f05dea35bb505a505308e5b3afc75e21a708265a))
* **agents:** keep the Claude endpoint helper registered after ready ([#1645](https://github.com/crevissepartners/projmux/issues/1645)) ([fad481a](https://github.com/crevissepartners/projmux/commit/fad481a568f2dfd8d47ace11448087f79c5ea756))
* **agents:** normalize process window provider spellings ([#1656](https://github.com/crevissepartners/projmux/issues/1656)) ([37e107a](https://github.com/crevissepartners/projmux/commit/37e107aa4c6103e458c375f24681a6d6091dd0a1))
* **agents:** resume an Agent marked offline after its host died without asking for a prompt ([#1672](https://github.com/crevissepartners/projmux/issues/1672)) ([828b6a0](https://github.com/crevissepartners/projmux/commit/828b6a01e5ecf8780519fb687225bd8454f18a34))
* **ai:** replace Claude settings atomically and refuse a file changed since the plan ([#1664](https://github.com/crevissepartners/projmux/issues/1664)) ([552ca1f](https://github.com/crevissepartners/projmux/commit/552ca1fe358964f1d95aca07d7da04d949f290d8))
* **approvals:** report the target agent provider ([#1655](https://github.com/crevissepartners/projmux/issues/1655)) ([7ff9862](https://github.com/crevissepartners/projmux/commit/7ff9862749b9a60f0a9540a2d846d796c582d1cd))
* **build:** update Go and stabilize legacy outbox timing ([#1641](https://github.com/crevissepartners/projmux/issues/1641)) ([5814981](https://github.com/crevissepartners/projmux/commit/5814981ca5084a860b8245ea2d51b538e12342cb))
* **ci:** split process host CLI suite time budgets ([#1634](https://github.com/crevissepartners/projmux/issues/1634)) ([d491b42](https://github.com/crevissepartners/projmux/commit/d491b429ba751ac9d8c8d49a82a3ee8b23c8736c))
* **cli:** align deprecated project delete help with singular refs ([#1666](https://github.com/crevissepartners/projmux/issues/1666)) ([cc5ae9e](https://github.com/crevissepartners/projmux/commit/cc5ae9edfa49e04d7f3e7b95d67cea5a3e937b6a))
* **cli:** honor advertised rename output and unregister project refs ([#1657](https://github.com/crevissepartners/projmux/issues/1657)) ([dcf4238](https://github.com/crevissepartners/projmux/commit/dcf4238d845a836cc076fc1ad5b7c8756a9361db))
* **config:** keep repeated tmux option updates idempotent ([#1658](https://github.com/crevissepartners/projmux/issues/1658)) ([aa73114](https://github.com/crevissepartners/projmux/commit/aa731145d2673aa493fbc82269a7d81cf990e0b1))
* **diagnostics:** distinguish detached peer source proof refusals ([#1688](https://github.com/crevissepartners/projmux/issues/1688)) ([e6569f6](https://github.com/crevissepartners/projmux/commit/e6569f604e763983d9ef7d2e77379a6afd971fdf))
* **guidance:** recover oversized stored project guidance ([#1621](https://github.com/crevissepartners/projmux/issues/1621)) ([8d6cb38](https://github.com/crevissepartners/projmux/commit/8d6cb38a30bcd124759719fb98dcc04ceb19af9f))
* **hooks:** clear the approval badge after a subagent's permission request is answered ([#1652](https://github.com/crevissepartners/projmux/issues/1652)) ([b7acf8e](https://github.com/crevissepartners/projmux/commit/b7acf8ef3d476e0b2209ddf6e2ed736eefc6d044))
* **hooks:** route managed hook notifications through the app socket ([#1673](https://github.com/crevissepartners/projmux/issues/1673)) ([64dc0f7](https://github.com/crevissepartners/projmux/commit/64dc0f7304cda022f4bcdc32adc079c465370834))
* **receipt:** report partial and agent-only project stops accurately ([#1677](https://github.com/crevissepartners/projmux/issues/1677)) ([af675f2](https://github.com/crevissepartners/projmux/commit/af675f2ad677446e86caf5dc122efd5761fb5ba6))
* **registry:** hand primary window to an Agent-anchored sibling ([#1674](https://github.com/crevissepartners/projmux/issues/1674)) ([fed8263](https://github.com/crevissepartners/projmux/commit/fed8263bc9af4a431fbbdf73db9daf31744177b6))
* **registryview:** show resume for retired resumable process agents ([#1676](https://github.com/crevissepartners/projmux/issues/1676)) ([530c573](https://github.com/crevissepartners/projmux/commit/530c5731c2ccc178b0305dc237d1f1da78f40ae7))
* **sdk:** distinguish Claude settings change reasons ([#1679](https://github.com/crevissepartners/projmux/issues/1679)) ([2844c86](https://github.com/crevissepartners/projmux/commit/2844c862163e25614b208565d5140fec064c52a9))
* **sdk:** handle an unfinished Codex host transfer on tmux relaunch the way the CLI does ([#1668](https://github.com/crevissepartners/projmux/issues/1668)) ([3de51e1](https://github.com/crevissepartners/projmux/commit/3de51e168b9f8ed83444e5dca58dcefdb5dd5a69))
* **sdk:** plan Codex relaunch settings and dry run reasons the way the CLI does ([#1670](https://github.com/crevissepartners/projmux/issues/1670)) ([d1ca076](https://github.com/crevissepartners/projmux/commit/d1ca07638aebbe69fcea2d1d5c7fc0c4a31f6883))
* **sdk:** preserve runtime facts for relaunch and capabilities ([#1684](https://github.com/crevissepartners/projmux/issues/1684)) ([9712a83](https://github.com/crevissepartners/projmux/commit/9712a834112725b853507df602af34408c341a04))
* **sdk:** refuse a relaunch blocked by an unfinished Codex transfer as an invalid request the way the CLI does ([#1671](https://github.com/crevissepartners/projmux/issues/1671)) ([61c886e](https://github.com/crevissepartners/projmux/commit/61c886e40ab1dd66bebd417054baa989b0cafc24))
* **sdk:** use captured PATH for Agent tmux deletion ([#1675](https://github.com/crevissepartners/projmux/issues/1675)) ([565f8b2](https://github.com/crevissepartners/projmux/commit/565f8b238d2d4f500a61e491ac30fbe95d9dfddb))
* **test:** clean up pmxb fixture roots after test runs ([#1654](https://github.com/crevissepartners/projmux/issues/1654)) ([9daaf70](https://github.com/crevissepartners/projmux/commit/9daaf70e79084728eeb9681a61a80f544f384d02))
* **tmux:** turn on focus-events so pane focus hooks clear the response-complete badge ([#1651](https://github.com/crevissepartners/projmux/issues/1651)) ([426b194](https://github.com/crevissepartners/projmux/commit/426b1940b741ecc061e2d427dc8788fcd48229b8))
* **usage:** use unknown for unclassified Codex refresh failures ([#1680](https://github.com/crevissepartners/projmux/issues/1680)) ([875b272](https://github.com/crevissepartners/projmux/commit/875b272e36796f3a9fd6b856fb9a5ee16d18719a))

## [0.17.2](https://github.com/crevissepartners/projmux/compare/v0.17.1...v0.17.2) (2026-10-18)


### Features

* **config:** expose central resource mode and visibility settings ([#1613](https://github.com/crevissepartners/projmux/issues/1613)) ([8843911](https://github.com/crevissepartners/projmux/commit/8843911b8ae88dab6c4af05b9948c3a3caf496a4))
* **guidance:** expose global guidance editing through CLI and SDK ([#1610](https://github.com/crevissepartners/projmux/issues/1610)) ([db09005](https://github.com/crevissepartners/projmux/commit/db09005b438c8a340f6bf3b34a9cb63a7703cfcb))
* **guidance:** expose project guidance management through CLI and SDK ([#1614](https://github.com/crevissepartners/projmux/issues/1614)) ([6a87a49](https://github.com/crevissepartners/projmux/commit/6a87a49ac04f04c3f1ea47d4525ffa9dee6d05a7))
* **links:** add explicit degraded registry options to link rules ([#1616](https://github.com/crevissepartners/projmux/issues/1616)) ([ffb3213](https://github.com/crevissepartners/projmux/commit/ffb3213cfc5eab7d1078742150a592ee1af6dd26))
* **profiles:** expose typed parsing and write-free previews ([#1612](https://github.com/crevissepartners/projmux/issues/1612)) ([c56b378](https://github.com/crevissepartners/projmux/commit/c56b378336f42793cecb2bf9dc92b9d6331f7b7e))

## [0.17.1](https://github.com/crevissepartners/projmux/compare/v0.17.0...v0.17.1) (2026-10-17)


### Features

* **accounts:** register provider account references ([#1565](https://github.com/crevissepartners/projmux/issues/1565)) ([cf3d29f](https://github.com/crevissepartners/projmux/commit/cf3d29f655032ce142257254cc6321b781e9b057))
* **agents:** ask asynchronous questions without blocking peer messages ([#1605](https://github.com/crevissepartners/projmux/issues/1605)) ([0fe7ed9](https://github.com/crevissepartners/projmux/commit/0fe7ed9ec64119fdb080e0dad89bf320c4fab3bb))
* **agents:** explain recorded resume recipe changes ([#1559](https://github.com/crevissepartners/projmux/issues/1559)) ([2546ad7](https://github.com/crevissepartners/projmux/commit/2546ad79ddc45410ebc7e195a376f4d62e18beca))
* **agents:** explain resume and relaunch settings ([#1574](https://github.com/crevissepartners/projmux/issues/1574)) ([28befdd](https://github.com/crevissepartners/projmux/commit/28befdd90b647f6b8f114d337c2948ea38e182ad))
* **agents:** recover explicit relaunch after host loss ([#1560](https://github.com/crevissepartners/projmux/issues/1560)) ([9f91c35](https://github.com/crevissepartners/projmux/commit/9f91c35a9c0d9e6406179528a0023af6cd2913a5))
* **agents:** tell managed agents to ask decisions with the question tool ([#1600](https://github.com/crevissepartners/projmux/issues/1600)) ([002aad8](https://github.com/crevissepartners/projmux/commit/002aad887bd2c1893f11325532d51acf6211cb8c))
* **agents:** use the central default host for new CLI agents ([#1544](https://github.com/crevissepartners/projmux/issues/1544)) ([c79edd8](https://github.com/crevissepartners/projmux/commit/c79edd8f17f2c90e8cce6bbbd9b50c3ef3d95bda))
* **core:** add read-only usage and archive projections ([#1550](https://github.com/crevissepartners/projmux/issues/1550)) ([69c483c](https://github.com/crevissepartners/projmux/commit/69c483c8a9c40cd005db7a883ee5c34d731175a7))
* **diagnostics:** add generic mutation lock measurements ([#1552](https://github.com/crevissepartners/projmux/issues/1552)) ([3533286](https://github.com/crevissepartners/projmux/commit/3533286ae3c87f7405307ccc9e78de3d070a5d95))
* **diagnostics:** register closed command outcome reasons ([#1553](https://github.com/crevissepartners/projmux/issues/1553)) ([9186898](https://github.com/crevissepartners/projmux/commit/9186898cbae604d6909e5beb41f8d0e5e0df7015))
* **guidance:** assemble default fragments and user guidance ([#1603](https://github.com/crevissepartners/projmux/issues/1603)) ([3c191af](https://github.com/crevissepartners/projmux/commit/3c191afbb14a2944ee1848906eeb3040ef0005ae))
* **guidance:** migrate legacy guidance and expose CLI controls ([#1606](https://github.com/crevissepartners/projmux/issues/1606)) ([2e36f62](https://github.com/crevissepartners/projmux/commit/2e36f6218219cb96e461a230a4cf3cdc8447f00a))
* **questions:** decline async Codex question sets ([#1583](https://github.com/crevissepartners/projmux/issues/1583)) ([c19e36a](https://github.com/crevissepartners/projmux/commit/c19e36a258fc2299d5128db15ac7736cf26fcd97))
* **questions:** record headless Codex async questions ([#1564](https://github.com/crevissepartners/projmux/issues/1564)) ([f0d0c09](https://github.com/crevissepartners/projmux/commit/f0d0c0921b6261f09c671b3036ffd7e309dd22cf))
* **questions:** submit headless Codex async answers ([#1570](https://github.com/crevissepartners/projmux/issues/1570)) ([d285ded](https://github.com/crevissepartners/projmux/commit/d285ded496d5de402f473a748a0c338110c85613))
* **sdk:** add exact agent turn control and delivery ([#1556](https://github.com/crevissepartners/projmux/issues/1556)) ([fd06bf5](https://github.com/crevissepartners/projmux/commit/fd06bf5177aad42de8b5ca590c0151dfd335202d))
* **sdk:** add exact tmux agent relaunch ([#1568](https://github.com/crevissepartners/projmux/issues/1568)) ([8a1a8a8](https://github.com/crevissepartners/projmux/commit/8a1a8a8c6643ff42ffe82004ad435f43341fefd4))
* **sdk:** create detached process agents ([#1561](https://github.com/crevissepartners/projmux/issues/1561)) ([4ecf3c2](https://github.com/crevissepartners/projmux/commit/4ecf3c228da7106fbde7e8c7e72364ff54afa0e2))
* **sdk:** delete headless agents through shared admission ([#1554](https://github.com/crevissepartners/projmux/issues/1554)) ([d2fb10e](https://github.com/crevissepartners/projmux/commit/d2fb10ed15a8b502aeb302b0fab561cec8cf785c))
* **sdk:** expose agent and project session history ([#1573](https://github.com/crevissepartners/projmux/issues/1573)) ([1e30c24](https://github.com/crevissepartners/projmux/commit/1e30c2446fafdffda7afffbba4b2c6b22b2026ba))
* **sdk:** expose existing host system samples ([#1604](https://github.com/crevissepartners/projmux/issues/1604)) ([6002b2d](https://github.com/crevissepartners/projmux/commit/6002b2dde38c892eefd3ea9b387867a31b6f56d3))
* **sdk:** relaunch process agents and move them between hosts ([#1601](https://github.com/crevissepartners/projmux/issues/1601)) ([6028c95](https://github.com/crevissepartners/projmux/commit/6028c952760345063af347cf6245eefcc07f1732))
* **sdk:** report the fields the CLI already shows in results ([#1578](https://github.com/crevissepartners/projmux/issues/1578)) ([b2eba35](https://github.com/crevissepartners/projmux/commit/b2eba35447830f5af914b3732cd7b5bf21ca2b16))
* **sdk:** resume process agents under a detached owner ([#1598](https://github.com/crevissepartners/projmux/issues/1598)) ([6c875e7](https://github.com/crevissepartners/projmux/commit/6c875e7511bc98ed03a8879f7d4e3b9fb9b2fc10))
* **sdk:** send peer messages and read their receipts ([#1591](https://github.com/crevissepartners/projmux/issues/1591)) ([089bcfa](https://github.com/crevissepartners/projmux/commit/089bcfa1b99d8e7a36f8297e7e6102ab106f438e))
* **sdk:** share one code for invalid executable options ([#1579](https://github.com/crevissepartners/projmux/issues/1579)) ([71055d4](https://github.com/crevissepartners/projmux/commit/71055d4cdc26580c841fde555103434bba189b46))
* **sdk:** stop headless agents with exact owner retirement ([#1551](https://github.com/crevissepartners/projmux/issues/1551)) ([0d3be25](https://github.com/crevissepartners/projmux/commit/0d3be25d45f4e80e1221bf55f1d7abab89d00aba))
* **sdk:** stop headless agents with their project ([#1557](https://github.com/crevissepartners/projmux/issues/1557)) ([e60efe9](https://github.com/crevissepartners/projmux/commit/e60efe9f66c1ce3e1bbfe7eee620b9bccae4973e))
* **sdk:** support native Codex agent resume ([#1555](https://github.com/crevissepartners/projmux/issues/1555)) ([a6ce2a8](https://github.com/crevissepartners/projmux/commit/a6ce2a8e6a380311894ffb88305faaf3b074b56b))
* **sdk:** support prompted native Codex agent creation ([#1548](https://github.com/crevissepartners/projmux/issues/1548)) ([8c5da5c](https://github.com/crevissepartners/projmux/commit/8c5da5c44505020f277673e412a2bf705ff214b2))


### Bug Fixes

* **agents:** accept valid process activations for idle waits ([#1609](https://github.com/crevissepartners/projmux/issues/1609)) ([2f93845](https://github.com/crevissepartners/projmux/commit/2f938453978555e8b212a51a8aae217fa9657b6e))
* **agents:** admit exact process pane deletion ([#1572](https://github.com/crevissepartners/projmux/issues/1572)) ([cbb5fe8](https://github.com/crevissepartners/projmux/commit/cbb5fe8d190605526741b906f1ed34c476b3f497))
* **agents:** inject peer context into active Codex turns ([#1567](https://github.com/crevissepartners/projmux/issues/1567)) ([bc1b851](https://github.com/crevissepartners/projmux/commit/bc1b851ce86ca17205a37a6b7bd9a7b2e5d09795))
* **agents:** preserve detached handshake deadline cause ([#1589](https://github.com/crevissepartners/projmux/issues/1589)) ([3a89bb0](https://github.com/crevissepartners/projmux/commit/3a89bb0715576caff1b5a34be07d2365615ac849))
* **agents:** record the profile digest used by relaunch ([#1563](https://github.com/crevissepartners/projmux/issues/1563)) ([ce9eb2a](https://github.com/crevissepartners/projmux/commit/ce9eb2a3e4222543d4a5ff18e0ec2a10790305f8))
* **agents:** treat a process that exits during identity read as absent ([#1588](https://github.com/crevissepartners/projmux/issues/1588)) ([84246f6](https://github.com/crevissepartners/projmux/commit/84246f6b34efa14c13f8b2d9fe2ee7c7bd28baa7))
* **claude:** retain ready helpers after a host read deadline ([#1607](https://github.com/crevissepartners/projmux/issues/1607)) ([2d2d2f5](https://github.com/crevissepartners/projmux/commit/2d2d2f5c42224a36d3a23abb116029df976bd31c))
* **install:** warn about incompatible Codex peer hosts ([#1571](https://github.com/crevissepartners/projmux/issues/1571)) ([87ee9d9](https://github.com/crevissepartners/projmux/commit/87ee9d97c05c71247f0f1e44c1ac48eaf3672f94))
* **instructions:** preserve typed refusal causes ([#1547](https://github.com/crevissepartners/projmux/issues/1547)) ([7086e22](https://github.com/crevissepartners/projmux/commit/7086e2291f00a938c312c782ecc769611ce1e319))
* **process:** admit Claude first input without blocking hooks ([#1558](https://github.com/crevissepartners/projmux/issues/1558)) ([57d414c](https://github.com/crevissepartners/projmux/commit/57d414c2a70534a6036e8d127fcb4687880fda46))
* **sdk:** match CLI refusal and error text ([#1577](https://github.com/crevissepartners/projmux/issues/1577)) ([f73bda9](https://github.com/crevissepartners/projmux/commit/f73bda9533583d2544b2b5ffd716d87fe4ea378f))
* **test:** make Claude lease readiness deterministic ([#1593](https://github.com/crevissepartners/projmux/issues/1593)) ([992d025](https://github.com/crevissepartners/projmux/commit/992d0253669890c9a1efc13bcad67d6629d0a646))
* **test:** make provider account writer retention deterministic ([#1569](https://github.com/crevissepartners/projmux/issues/1569)) ([de4c766](https://github.com/crevissepartners/projmux/commit/de4c7664667b2cb1b4f5705f49e23870c1c2b181))

## [0.17.0](https://github.com/crevissepartners/projmux/compare/v0.16.1...v0.17.0) (2026-10-13)


### ⚠ BREAKING CHANGES

* **questions:** Per-Agent question annotations no longer override global policy; legacy enable and disable succeed without effect.
* **metadata:** add Registry schema v5 with pane runtime kind and process bindings ([#1427](https://github.com/crevissepartners/projmux/issues/1427))

### Features

* **agent:** add typed owned process settings producers ([#1472](https://github.com/crevissepartners/projmux/issues/1472)) ([f9abac6](https://github.com/crevissepartners/projmux/commit/f9abac6439e3c132075ca2e7f526aa826fbb3b1c))
* **agent:** create foreground Claude process agents ([#1443](https://github.com/crevissepartners/projmux/issues/1443)) ([4cce7c5](https://github.com/crevissepartners/projmux/commit/4cce7c53d03cda6c443e6382a20c5d571e557843))
* **agent:** create foreground Codex process agents ([#1444](https://github.com/crevissepartners/projmux/issues/1444)) ([30d4d8c](https://github.com/crevissepartners/projmux/commit/30d4d8c43cca028e6729a05248b0ee1bccaea8b4))
* **agent:** give Codex agents their project's label link rules on fresh creates ([#1382](https://github.com/crevissepartners/projmux/issues/1382)) ([b929e71](https://github.com/crevissepartners/projmux/commit/b929e71577a2a81fc8d39798671a24e8f3dcac1a))
* **agent:** move Claude agents between tmux and process hosts on relaunch ([#1456](https://github.com/crevissepartners/projmux/issues/1456)) ([a9884a6](https://github.com/crevissepartners/projmux/commit/a9884a65cae9cfbf7112bd133a351a5edf3e0ba7))
* **agent:** move Codex agents between tmux and process hosts on relaunch ([#1459](https://github.com/crevissepartners/projmux/issues/1459)) ([f3fee19](https://github.com/crevissepartners/projmux/commit/f3fee19e64349b8a32b195b5081b4da280bdd7b5))
* **agent:** relaunch process-hosted Claude agents with a new launch configuration ([#1450](https://github.com/crevissepartners/projmux/issues/1450)) ([a930ef5](https://github.com/crevissepartners/projmux/commit/a930ef504e9f8cd1043968e72f93e21e65e43bed))
* **agent:** relaunch process-hosted Codex agents with a new launch configuration ([#1455](https://github.com/crevissepartners/projmux/issues/1455)) ([a951166](https://github.com/crevissepartners/projmux/commit/a95116609b3c0230928c7237ebbbd44983169e17))
* **agent:** reopen a Codex question popup whose client left instead of handing the question back ([#1381](https://github.com/crevissepartners/projmux/issues/1381)) ([8f0d89e](https://github.com/crevissepartners/projmux/commit/8f0d89e0fdc1f63a0428246abfcb908ad5fcd3d6))
* **agent:** resume process agents ([#1445](https://github.com/crevissepartners/projmux/issues/1445)) ([d329fe8](https://github.com/crevissepartners/projmux/commit/d329fe88f876b50b6133f799cbc5990c46ca3bc2))
* **agents:** attach new tmux Codex agents to a fresh broker runtime while the old one drains ([#1488](https://github.com/crevissepartners/projmux/issues/1488)) ([9e4ac3b](https://github.com/crevissepartners/projmux/commit/9e4ac3b3c9e8ddde2f9980ead9a6c6769f2242f8))
* **agents:** create a headless Agent in a new Window that never touches tmux ([#1501](https://github.com/crevissepartners/projmux/issues/1501)) ([57cbe04](https://github.com/crevissepartners/projmux/commit/57cbe0495303bbd4195e21af58060d8f28bf7de5))
* **agents:** give each Project its own common instructions ([#1500](https://github.com/crevissepartners/projmux/issues/1500)) ([5f38b77](https://github.com/crevissepartners/projmux/commit/5f38b770e02485a57f4c7680965c9c33446f80ed))
* **agents:** prepare a host-lost Claude agent for its first input ([#1498](https://github.com/crevissepartners/projmux/issues/1498)) ([1f7ee96](https://github.com/crevissepartners/projmux/commit/1f7ee968f760e1ecf9dd681fba8d2094232bbfee))
* **agents:** record the process-hosted caller as creator ([#1469](https://github.com/crevissepartners/projmux/issues/1469)) ([96d7b7a](https://github.com/crevissepartners/projmux/commit/96d7b7a8e5a8549a41423bce47184ef7501511d0))
* **agents:** report a detached process owner in host observations ([#1490](https://github.com/crevissepartners/projmux/issues/1490)) ([cf3d1d1](https://github.com/crevissepartners/projmux/commit/cf3d1d1960a009e58272db0b0e7f176fb1050c52))
* **agents:** report the process owner protocol, revision, and turn state ([#1480](https://github.com/crevissepartners/projmux/issues/1480)) ([eac9309](https://github.com/crevissepartners/projmux/commit/eac930965510733b086bdecd581d08210d2ceaca))
* **agents:** resume a process conversation whose owner and provider are both gone ([#1495](https://github.com/crevissepartners/projmux/issues/1495)) ([deef395](https://github.com/crevissepartners/projmux/commit/deef395e2a60b2dca7fca7007d03a9b158428585))
* **agents:** route owned Codex user input with typed delivery receipts ([#1466](https://github.com/crevissepartners/projmux/issues/1466)) ([8a5b3dc](https://github.com/crevissepartners/projmux/commit/8a5b3dcf2e496abcb200f60129ea8a9b0b195ba7))
* **agents:** support detached process agent creation ([#1536](https://github.com/crevissepartners/projmux/issues/1536)) ([7c1c7d7](https://github.com/crevissepartners/projmux/commit/7c1c7d71d5f9267ca83474bc9df64b53f548a700))
* **agents:** support detached process agent relaunch ([#1540](https://github.com/crevissepartners/projmux/issues/1540)) ([b46d163](https://github.com/crevissepartners/projmux/commit/b46d163678cd59dca9e1d9ba124167cbd8f8e87a))
* **agents:** support detached process agent resume ([#1538](https://github.com/crevissepartners/projmux/issues/1538)) ([ad8d675](https://github.com/crevissepartners/projmux/commit/ad8d675bb79b2a25003a8a86826a71fe920eb487))
* **agent:** start new process Claude agents in auto permission mode ([#1460](https://github.com/crevissepartners/projmux/issues/1460)) ([722489f](https://github.com/crevissepartners/projmux/commit/722489f564a388f095dd23731b02135378d779ff))
* **agents:** use auto permission mode for all headless Claude launches ([#1468](https://github.com/crevissepartners/projmux/issues/1468)) ([6657bf1](https://github.com/crevissepartners/projmux/commit/6657bf111c9274da0e6eb2f217ba7e8422116b3f))
* **agent:** tell Codex agents their own agent uid for --creator and --source ([#1386](https://github.com/crevissepartners/projmux/issues/1386)) ([b79af45](https://github.com/crevissepartners/projmux/commit/b79af45e5a9e56799fcea1a995cb63d1e939e672))
* **agent:** wait for the first input after a process Claude relaunch ([#1458](https://github.com/crevissepartners/projmux/issues/1458)) ([3ecf4c6](https://github.com/crevissepartners/projmux/commit/3ecf4c6791436c9db623e162be74c0dbfa82f852))
* **agent:** wake a deferred process agent with a peer message ([#1453](https://github.com/crevissepartners/projmux/issues/1453)) ([d968939](https://github.com/crevissepartners/projmux/commit/d968939cad2ff6f7ac9d54f9ac65f7e21d7853c4))
* **attention:** keep process-hosted pane attention per generation without tmux options ([#1414](https://github.com/crevissepartners/projmux/issues/1414)) ([03f488e](https://github.com/crevissepartners/projmux/commit/03f488eb3abe385df6398163c4a28232242fb0ab))
* **cli:** deliver one input as a new or steered Codex turn through the public CLI ([#1523](https://github.com/crevissepartners/projmux/issues/1523)) ([1575090](https://github.com/crevissepartners/projmux/commit/1575090b0d84370722a8558803e83dc7f740e5f0))
* **cli:** list project candidates through the public CLI and the v0 library ([#1522](https://github.com/crevissepartners/projmux/issues/1522)) ([d7a7904](https://github.com/crevissepartners/projmux/commit/d7a79043fa9305aae16d2aae9a112b4be273dbd2))
* **cli:** manage project link rules through the public CLI and the v0 library ([#1519](https://github.com/crevissepartners/projmux/issues/1519)) ([771f7cf](https://github.com/crevissepartners/projmux/commit/771f7cf2d18b48faae1c4699568c2fc23189d04d))
* **config:** add a central default agent host setting ([#1542](https://github.com/crevissepartners/projmux/issues/1542)) ([f8e2008](https://github.com/crevissepartners/projmux/commit/f8e2008223d6da5e252e77286c0d8c43fa1c53d4))
* **delete:** refuse to delete protected agents ([#1530](https://github.com/crevissepartners/projmux/issues/1530)) ([ef52a86](https://github.com/crevissepartners/projmux/commit/ef52a865187c8427c6ee9146605f48ae917aa693))
* **diagnostics:** journal each Codex broker refusal with its closed reason ([#1389](https://github.com/crevissepartners/projmux/issues/1389)) ([4ad8582](https://github.com/crevissepartners/projmux/commit/4ad85825ddc52c7c8f8fb3aa71e8dbfa70d59836))
* **diagnostics:** record why a headless agent owner stopped ([#1504](https://github.com/crevissepartners/projmux/issues/1504)) ([cecfc6c](https://github.com/crevissepartners/projmux/commit/cecfc6cb9b6895ee66b06ab8c5d628c76c2eede9))
* **hooks:** opt post-create hooks into process agents ([#1441](https://github.com/crevissepartners/projmux/issues/1441)) ([ea2b12b](https://github.com/crevissepartners/projmux/commit/ea2b12bec052e4cae8d300bd8750ce0597c52c9b))
* **hooks:** prepare process post-create failure handling ([#1436](https://github.com/crevissepartners/projmux/issues/1436)) ([aecc143](https://github.com/crevissepartners/projmux/commit/aecc143be6b8498836db9bb435f4be16d9070335))
* **install:** count process owners in the install census and stop version-changing installs ([#1484](https://github.com/crevissepartners/projmux/issues/1484)) ([98bf1d9](https://github.com/crevissepartners/projmux/commit/98bf1d923face30d2fa2b378520a91c57261c5a4))
* **lifecycle:** keep protected agents and record automatic removals ([#1532](https://github.com/crevissepartners/projmux/issues/1532)) ([9c52243](https://github.com/crevissepartners/projmux/commit/9c52243241ff62b148453fa3b132e40cdcf0ce01))
* **metadata:** add Registry schema v5 with pane runtime kind and process bindings ([#1427](https://github.com/crevissepartners/projmux/issues/1427)) ([924dcbb](https://github.com/crevissepartners/projmux/commit/924dcbb9627f0a80b7eeafe6e34741d78fd389ef))
* **picker:** show a virtual Window as headless and open it in tmux ([#1506](https://github.com/crevissepartners/projmux/issues/1506)) ([8820995](https://github.com/crevissepartners/projmux/commit/882099522c49273dd837750cfcb33485df18c6ab))
* **processhost:** bind process-hosted Claude to its endpoint with one control writer ([#1410](https://github.com/crevissepartners/projmux/issues/1410)) ([1fd85b6](https://github.com/crevissepartners/projmux/commit/1fd85b697a270abff19349c8e71806dbfdbe7a0c))
* **processhost:** bind process-hosted Codex with one control writer ([#1411](https://github.com/crevissepartners/projmux/issues/1411)) ([be4a551](https://github.com/crevissepartners/projmux/commit/be4a5511b753a2dcde45efa0a5f7924b24fbb190))
* **processhost:** expire uncertain message reservations and recover a damaged attention store ([#1426](https://github.com/crevissepartners/projmux/issues/1426)) ([bc2be44](https://github.com/crevissepartners/projmux/commit/bc2be4409c90a0aa7bb1ae9d5affd34ee9c5e0d3))
* **processhost:** own a dedicated Codex app-server over stdio ([#1409](https://github.com/crevissepartners/projmux/issues/1409)) ([f6ed700](https://github.com/crevissepartners/projmux/commit/f6ed700667e731e21e8d3736690860c73c7d6d7a))
* **processhost:** resume a recorded provider session into a new generation ([#1417](https://github.com/crevissepartners/projmux/issues/1417)) ([aea23c0](https://github.com/crevissepartners/projmux/commit/aea23c0842f86efc5cd6ad4d42438eb79b653c6a))
* **processhost:** steer active Codex user input ([#1457](https://github.com/crevissepartners/projmux/issues/1457)) ([dd7852a](https://github.com/crevissepartners/projmux/commit/dd7852a1f7f50c12556256e8e68465abaa8a7ac4))
* **profiles:** scope a profile to one Project ([#1499](https://github.com/crevissepartners/projmux/issues/1499)) ([d2360cf](https://github.com/crevissepartners/projmux/commit/d2360cf8c3251e05dcb5bcf12e293d06e181b751))
* **questions:** make global ask policy apply to every agent ([#1461](https://github.com/crevissepartners/projmux/issues/1461)) ([5e82ae2](https://github.com/crevissepartners/projmux/commit/5e82ae22cd1e1731be13fbed2859dde1f18c9c76))
* **resourcegraph:** keep process-hosted panes typed through inventory, convergence, and admission ([#1412](https://github.com/crevissepartners/projmux/issues/1412)) ([06e5a53](https://github.com/crevissepartners/projmux/commit/06e5a5334371dd5b786bc4612364d027f73d0c2c))
* **runtime:** add an owned process host and Claude stream adapter ([#1406](https://github.com/crevissepartners/projmux/issues/1406)) ([6ad4261](https://github.com/crevissepartners/projmux/commit/6ad4261f233de490951b28a4cfdc5cfc6de8d1d4))
* **runtime:** bind Claude process helpers to v5 ownership ([#1434](https://github.com/crevissepartners/projmux/issues/1434)) ([b5ccb03](https://github.com/crevissepartners/projmux/commit/b5ccb0398cfa741257ae097a5c6701256b8bd6f1))
* **runtime:** bind Codex process hosts to v5 ownership ([#1435](https://github.com/crevissepartners/projmux/issues/1435)) ([536020c](https://github.com/crevissepartners/projmux/commit/536020c2ae5b5f24b87342f5a3b084379316665f))
* **runtime:** enforce process capabilities during convergence ([#1431](https://github.com/crevissepartners/projmux/issues/1431)) ([4d8eba0](https://github.com/crevissepartners/projmux/commit/4d8eba0035c98e444e57fe43a79e06764b7d7b5b))
* **runtime:** observe exact process hosts in public reads ([#1429](https://github.com/crevissepartners/projmux/issues/1429)) ([e02760c](https://github.com/crevissepartners/projmux/commit/e02760c6446f3dde94db5d19add548ffa09eb53d))
* **runtime:** project process attention and readable status ([#1430](https://github.com/crevissepartners/projmux/issues/1430)) ([d5cea08](https://github.com/crevissepartners/projmux/commit/d5cea088998b534b3b4db2f47046152dcf02fa93))
* **runtime:** record resumable process agents ([#1439](https://github.com/crevissepartners/projmux/issues/1439)) ([9f2211f](https://github.com/crevissepartners/projmux/commit/9f2211fa1794886f93780ad471c88b2e38b768d7))
* **runtime:** return owned host transfer lifetime to callers ([#1463](https://github.com/crevissepartners/projmux/issues/1463)) ([f0150f4](https://github.com/crevissepartners/projmux/commit/f0150f49f1003b4ec735979d45769437488b217f))
* **sdk:** create agents through the v0 library ([#1537](https://github.com/crevissepartners/projmux/issues/1537)) ([981047d](https://github.com/crevissepartners/projmux/commit/981047de5099ff68b20ad08f10fb8fa58894688c))
* **sdk:** create windows and panes through the v0 library ([#1535](https://github.com/crevissepartners/projmux/issues/1535)) ([0fa1a28](https://github.com/crevissepartners/projmux/commit/0fa1a287a91711d4eb56c8de46c5039bdc165a1d))
* **sdk:** delete panes and agents through the v0 library ([#1527](https://github.com/crevissepartners/projmux/issues/1527)) ([b4abbe6](https://github.com/crevissepartners/projmux/commit/b4abbe6c46ef6489062ab1bd740a7a683f21c52c))
* **sdk:** delete windows through the v0 library ([#1526](https://github.com/crevissepartners/projmux/issues/1526)) ([1699b7e](https://github.com/crevissepartners/projmux/commit/1699b7ee1ad3163a1014a92eeca7daffb9063601))
* **sdk:** expose instruction operations as a v0 library ([#1508](https://github.com/crevissepartners/projmux/issues/1508)) ([6291a17](https://github.com/crevissepartners/projmux/commit/6291a176700d640a6aebd2a1c93263fe9049c059))
* **sdk:** list and answer agent questions through the v0 library ([#1516](https://github.com/crevissepartners/projmux/issues/1516)) ([0f50b09](https://github.com/crevissepartners/projmux/commit/0f50b094e1a3345da7f72de58a643952aee6fb86))
* **sdk:** list, answer and review agent approvals through the v0 library ([#1517](https://github.com/crevissepartners/projmux/issues/1517)) ([9c9e607](https://github.com/crevissepartners/projmux/commit/9c9e6077e52d42a0f23a4442683ce34fdb5c69d8))
* **sdk:** manage profiles through the v0 library ([#1514](https://github.com/crevissepartners/projmux/issues/1514)) ([c9a6e70](https://github.com/crevissepartners/projmux/commit/c9a6e70aefc06658214c7942ee7a3debb76fe9fb))
* **sdk:** observe one tmux server through the v0 library ([#1511](https://github.com/crevissepartners/projmux/issues/1511)) ([a15ea51](https://github.com/crevissepartners/projmux/commit/a15ea51bc41faa972e9d1e0c6736c27f4c620d41))
* **sdk:** read agent capabilities and model suggestions through the v0 library ([#1513](https://github.com/crevissepartners/projmux/issues/1513)) ([b027eeb](https://github.com/crevissepartners/projmux/commit/b027eeb456da5c2526f04519b427c24f98158ad6))
* **sdk:** read and change settings, usage snapshots and notifications through the v0 library ([#1515](https://github.com/crevissepartners/projmux/issues/1515)) ([595d82e](https://github.com/crevissepartners/projmux/commit/595d82e0c3d99b46fd57133bcd263a4b55f6e17a))
* **sdk:** read projmux resources through the v0 library ([#1510](https://github.com/crevissepartners/projmux/issues/1510)) ([0e08c16](https://github.com/crevissepartners/projmux/commit/0e08c16137150616c22c28e8b25bfaf799c3d671))
* **sdk:** record create outcomes through an optional recorder ([#1541](https://github.com/crevissepartners/projmux/issues/1541)) ([bd641f8](https://github.com/crevissepartners/projmux/commit/bd641f82e4a7f8aecbcb13f8dc0182b06f2e8ccd))
* **sdk:** refuse to stop a project while process agents run ([#1534](https://github.com/crevissepartners/projmux/issues/1534)) ([cf2484f](https://github.com/crevissepartners/projmux/commit/cf2484f769d13f9be53d8618bf6216853e6282e5))
* **sdk:** register projects through the v0 library ([#1520](https://github.com/crevissepartners/projmux/issues/1520)) ([e978e7d](https://github.com/crevissepartners/projmux/commit/e978e7dc78bb1b87194703335e4ab87762d4b28d))
* **sdk:** rename projects, windows, panes and agents through the v0 library ([#1521](https://github.com/crevissepartners/projmux/issues/1521)) ([5251bd0](https://github.com/crevissepartners/projmux/commit/5251bd03ba09157501a135305dbd75f32411aec8))
* **sdk:** resume agents through the v0 library ([#1539](https://github.com/crevissepartners/projmux/issues/1539)) ([6ee981e](https://github.com/crevissepartners/projmux/commit/6ee981e2876278ac0f0553f1c5e4dd6e3c9d28f2))
* **sdk:** stop projects through the v0 library ([#1529](https://github.com/crevissepartners/projmux/issues/1529)) ([b1c53b4](https://github.com/crevissepartners/projmux/commit/b1c53b4863314d78455e3a09921902329bcb8b96))
* **sdk:** unregister projects through the v0 library ([#1524](https://github.com/crevissepartners/projmux/issues/1524)) ([ddef2f2](https://github.com/crevissepartners/projmux/commit/ddef2f28944e5f7267f7738f5a93ff58a5c884c0))
* **stop:** stop headless agents when a project is stopped ([#1533](https://github.com/crevissepartners/projmux/issues/1533)) ([2c47906](https://github.com/crevissepartners/projmux/commit/2c47906a09d52d45f5e7759d478a665fb7141968))
* **update:** pin the update candidate and refuse schema changes before publication ([#1448](https://github.com/crevissepartners/projmux/issues/1448)) ([df6f6e5](https://github.com/crevissepartners/projmux/commit/df6f6e52e5253bd3f1f14c9be466c98529e730de))
* **usage:** record and read thirty-day metric history ([#1449](https://github.com/crevissepartners/projmux/issues/1449)) ([2381699](https://github.com/crevissepartners/projmux/commit/2381699585208bc0f177b6ea00cdc8b0ac3a906c))
* **windows:** materialize a virtual Window when it needs tmux ([#1503](https://github.com/crevissepartners/projmux/issues/1503)) ([df83d25](https://github.com/crevissepartners/projmux/commit/df83d25fa970b4f599b4417977df1f7ab7c598ac))
* **windows:** return a Window to virtual when its last tmux Pane leaves ([#1502](https://github.com/crevissepartners/projmux/issues/1502)) ([f673da1](https://github.com/crevissepartners/projmux/commit/f673da159504618889e2b58f2a3f99a029fda823))


### Bug Fixes

* **agent:** apply a Codex relaunch's model, effort, sandbox and approval to the thread's next turns ([#1384](https://github.com/crevissepartners/projmux/issues/1384)) ([847e976](https://github.com/crevissepartners/projmux/commit/847e9761382fc33ddba101ea39e1fefb1c623206))
* **agent:** bind process agent sessions like tmux agents ([#1454](https://github.com/crevissepartners/projmux/issues/1454)) ([2623613](https://github.com/crevissepartners/projmux/commit/26236130e0579ef266c7fc86544185571d3887fb))
* **agent:** delete process agents without tmux ([#1451](https://github.com/crevissepartners/projmux/issues/1451)) ([5f673ec](https://github.com/crevissepartners/projmux/commit/5f673ece0558524d4968abcb847413115e06eb1c))
* **agents:** anchor peer replies to the receiving agent ([#1465](https://github.com/crevissepartners/projmux/issues/1465)) ([4ab5351](https://github.com/crevissepartners/projmux/commit/4ab535104905f52f77f149a20d1d23c40ec5b431))
* **agents:** free a headless Claude join slot once the provider consumes it ([#1507](https://github.com/crevissepartners/projmux/issues/1507)) ([568b283](https://github.com/crevissepartners/projmux/commit/568b283a99fd8db0245cec8ad440c3c6b2bb6e6d))
* **agents:** hold peer messages to a busy headless Claude until its turn ends ([#1470](https://github.com/crevissepartners/projmux/issues/1470)) ([a84177b](https://github.com/crevissepartners/projmux/commit/a84177b26f5b2c3ea832e50c618300fb9fd6521c))
* **agents:** join a peer message into a running headless Claude turn ([#1505](https://github.com/crevissepartners/projmux/issues/1505)) ([8e059e7](https://github.com/crevissepartners/projmux/commit/8e059e74301b03933fa611ef6457d5aeb3dd2fbd))
* **agents:** keep a headless Codex agent alive through turns it starts ([#1496](https://github.com/crevissepartners/projmux/issues/1496)) ([75dcad7](https://github.com/crevissepartners/projmux/commit/75dcad74235f62717222d946cc7ca579f9c7c79b))
* **agents:** keep a new tmux Codex agent's lifecycle observer attached ([#1482](https://github.com/crevissepartners/projmux/issues/1482)) ([e49e6ea](https://github.com/crevissepartners/projmux/commit/e49e6eae43a76cb9d28fc28b691167ceb30e25fb))
* **agents:** keep headless Claude alive through turns it starts and join input to the running turn ([#1473](https://github.com/crevissepartners/projmux/issues/1473)) ([efd2aba](https://github.com/crevissepartners/projmux/commit/efd2aba08aae4f7eca27a3d43da9bde83dc0b81f))
* **agents:** keep held message order and provider-turn permission requests intact ([#1474](https://github.com/crevissepartners/projmux/issues/1474)) ([7c25eec](https://github.com/crevissepartners/projmux/commit/7c25eec10630de4063086ef0ecd57c6e717970db))
* **agents:** name every busy refusal for headless Claude input ([#1476](https://github.com/crevissepartners/projmux/issues/1476)) ([b21145b](https://github.com/crevissepartners/projmux/commit/b21145b2d70510b66c62a442b8823fdaf764157a))
* **agents:** record an owner-initiated process stop as a normal exit ([#1497](https://github.com/crevissepartners/projmux/issues/1497)) ([90bcdbb](https://github.com/crevissepartners/projmux/commit/90bcdbbc9ebf65a27cbfbe7897abef62e81a11b5))
* **agents:** refuse Codex resume on conflicting attention ownership ([#1491](https://github.com/crevissepartners/projmux/issues/1491)) ([9442530](https://github.com/crevissepartners/projmux/commit/9442530b93f15bae5a2e05481d88bf1565bd4594))
* **agents:** resolve process-hosted senders for Claude peer handoff ([#1471](https://github.com/crevissepartners/projmux/issues/1471)) ([9b976bd](https://github.com/crevissepartners/projmux/commit/9b976bd9076589c05ce6fd214624aa7eae3ff716))
* **agents:** resume Codex with a retired attention generation ([#1492](https://github.com/crevissepartners/projmux/issues/1492)) ([57106c4](https://github.com/crevissepartners/projmux/commit/57106c4af921f06c3532741eb841e0a24a1894e6))
* **agents:** steer a peer message into a running process-hosted Codex turn ([#1483](https://github.com/crevissepartners/projmux/issues/1483)) ([0aa291b](https://github.com/crevissepartners/projmux/commit/0aa291bdceb702db5eda7e51c3581fe629bb406f))
* **agents:** steer a running process-hosted Codex turn from the CLI ([#1477](https://github.com/crevissepartners/projmux/issues/1477)) ([5e9da0f](https://github.com/crevissepartners/projmux/commit/5e9da0f7c8785dc9d2426bb4d9b5a1b10a1eb8b4))
* **agents:** stop a process owner whose generation the Registry abandoned ([#1489](https://github.com/crevissepartners/projmux/issues/1489)) ([516ed1c](https://github.com/crevissepartners/projmux/commit/516ed1c9d29e06a4f12215f43bdbd5d9d160fe94))
* **agent:** tell Codex agents to pass --socket only to commands that take it ([#1408](https://github.com/crevissepartners/projmux/issues/1408)) ([f031cd5](https://github.com/crevissepartners/projmux/commit/f031cd5a0f16acedb29d9cd000a3b59d3ce7da0c))
* **agent:** wait out a slow store writer before refusing an answer or a new request as busy ([#1394](https://github.com/crevissepartners/projmux/issues/1394)) ([00a5f44](https://github.com/crevissepartners/projmux/commit/00a5f4485b3fe4e309fe3526e00a41cdd1788130))
* **app:** preserve unrelated fd 3 in the claude endpoint helper ([#1493](https://github.com/crevissepartners/projmux/issues/1493)) ([d2deda6](https://github.com/crevissepartners/projmux/commit/d2deda6d6d88ed18d3b985e8df125b52f58c9921))
* **attention:** keep the process attention store lock bounded under load ([#1416](https://github.com/crevissepartners/projmux/issues/1416)) ([192a549](https://github.com/crevissepartners/projmux/commit/192a549d46404d66f2ff4a2644f62db7b8eeff6f))
* **codex:** read fresh lifecycle without full conversation history ([#1462](https://github.com/crevissepartners/projmux/issues/1462)) ([1313949](https://github.com/crevissepartners/projmux/commit/1313949afcce44fcb5ad4f6ed05986390c4a830a))
* **codex:** start the shared Codex app server without the caller's pane identity ([#1385](https://github.com/crevissepartners/projmux/issues/1385)) ([ec632ad](https://github.com/crevissepartners/projmux/commit/ec632ad35066d73097c9c347dce94d7e72a9bc44))
* **deps:** update the Go toolchain to go1.26.9 for standard library vulnerabilities ([#1478](https://github.com/crevissepartners/projmux/issues/1478)) ([e402fda](https://github.com/crevissepartners/projmux/commit/e402fda16ef4b859eef1272453bb461dca123380))
* **doctor:** count residual processes by whether they serve this state domain ([#1390](https://github.com/crevissepartners/projmux/issues/1390)) ([442a900](https://github.com/crevissepartners/projmux/commit/442a900389f605af9d3970007a9017a5c57d3280))
* **hooks:** keep Claude busy while background work runs ([#1467](https://github.com/crevissepartners/projmux/issues/1467)) ([834b537](https://github.com/crevissepartners/projmux/commit/834b537d310d12dcb1f0753f6c698f05d2f841e6))
* **hooks:** keep finished subagents from reopening Claude busy state ([#1475](https://github.com/crevissepartners/projmux/issues/1475)) ([dbdced4](https://github.com/crevissepartners/projmux/commit/dbdced45526b3854f4278e803804f3f2e09dcee0))
* **install:** name the state domain and home of each unreachable replacement target ([#1388](https://github.com/crevissepartners/projmux/issues/1388)) ([1452fa1](https://github.com/crevissepartners/projmux/commit/1452fa193fb94c5e57585dd8a8547b8bf4fbb0c8))
* **install:** report confirmed other-domain brokers without failing replacement ([#1413](https://github.com/crevissepartners/projmux/issues/1413)) ([d56e0a6](https://github.com/crevissepartners/projmux/commit/d56e0a6bd60374a9d9b9ee33041382284d70394d))
* **processhost:** allow graceful provider shutdown before termination ([#1407](https://github.com/crevissepartners/projmux/issues/1407)) ([12ea91a](https://github.com/crevissepartners/projmux/commit/12ea91ae8dae8d24ddda35e772e23c1ad9057ba1))
* **processhost:** bound process host history to live turns and admit exact foreground peers ([#1421](https://github.com/crevissepartners/projmux/issues/1421)) ([4dff6ed](https://github.com/crevissepartners/projmux/commit/4dff6ed295d4914ca61a4d5642b54cbd3f58f0db))
* **processhost:** pass headless providers an allowlisted environment ([#1485](https://github.com/crevissepartners/projmux/issues/1485)) ([3718a3e](https://github.com/crevissepartners/projmux/commit/3718a3e06642350b9c813f7f5954c4170717116a))
* **processhost:** reap orphaned descendants under the supervisor subreaper ([#1479](https://github.com/crevissepartners/projmux/issues/1479)) ([b7b9cc7](https://github.com/crevissepartners/projmux/commit/b7b9cc795a280fb5ad1d9bdfda03df2b0794e680))
* **processhost:** remove the host socket directory when a process host stops ([#1419](https://github.com/crevissepartners/projmux/issues/1419)) ([f20d744](https://github.com/crevissepartners/projmux/commit/f20d744c946691efd56731115804d58b5b63d740))
* **process:** keep a headless provider running when attention writes fail ([#1525](https://github.com/crevissepartners/projmux/issues/1525)) ([e6e99dc](https://github.com/crevissepartners/projmux/commit/e6e99dc457c253d91c7f6c06ad12a6c81b9dbae6))
* **resourcegraph:** count process panes when deriving window and project status ([#1528](https://github.com/crevissepartners/projmux/issues/1528)) ([898eb11](https://github.com/crevissepartners/projmux/commit/898eb1129b542a730438ec2dd323865f0974777e))
* **resourcegraph:** refuse process-hosted pane anchors for create pane before tmux ([#1415](https://github.com/crevissepartners/projmux/issues/1415)) ([f5d86aa](https://github.com/crevissepartners/projmux/commit/f5d86aac7c59ec87e237b59e0623692c22006aaa))
* **runtime:** preserve attention badges and bounded lease cleanup ([#1433](https://github.com/crevissepartners/projmux/issues/1433)) ([57d974a](https://github.com/crevissepartners/projmux/commit/57d974a2a4079f7abc14c7de0cd0dadf4c99dffd))
* **runtime:** project retired process agents as offline ([#1447](https://github.com/crevissepartners/projmux/issues/1447)) ([cb6f396](https://github.com/crevissepartners/projmux/commit/cb6f396bcb217d1dfaebaa2b7c82a52ea245849c))
* **sdk:** read SDK refusals and usage paths from SDK inputs only ([#1518](https://github.com/crevissepartners/projmux/issues/1518)) ([12b65d7](https://github.com/crevissepartners/projmux/commit/12b65d7f4f44f6faeed6ae130f6efe7a4efbe1a1))
* **usage:** record Claude limit snapshots taken during the collect walk in history ([#1509](https://github.com/crevissepartners/projmux/issues/1509)) ([e8cb19c](https://github.com/crevissepartners/projmux/commit/e8cb19ce26714b1af8b2780af7f4f63a2f6e6d04))


### Performance Improvements

* **agents:** stop reading the whole Registry on every Claude endpoint check ([#1487](https://github.com/crevissepartners/projmux/issues/1487)) ([17b62f2](https://github.com/crevissepartners/projmux/commit/17b62f2254bc1e10ac7c8c2dd193751e3041117d))
* **agents:** wake the process owner on host changes instead of polling ([#1486](https://github.com/crevissepartners/projmux/issues/1486)) ([837bbf8](https://github.com/crevissepartners/projmux/commit/837bbf821189ba913fffd010c45be2ef14d2faf4))
* **codex:** check the lifecycle binding every 250ms instead of 25ms ([#1432](https://github.com/crevissepartners/projmux/issues/1432)) ([17818db](https://github.com/crevissepartners/projmux/commit/17818db836493cdb0bccc29ec14507f3e0f7ab33))

## [0.16.1](https://github.com/crevissepartners/projmux/compare/v0.16.0...v0.16.1) (2026-09-30)


### Features

* **agent:** answer Claude permission prompts from the command line ([#1275](https://github.com/crevissepartners/projmux/issues/1275)) ([5f90fe6](https://github.com/crevissepartners/projmux/commit/5f90fe622efc651913b3e60499546727cbe11e43))
* **agent:** answer Codex approval requests with agent approval list and answer ([#1306](https://github.com/crevissepartners/projmux/issues/1306)) ([372d9c5](https://github.com/crevissepartners/projmux/commit/372d9c579fc668f903ed8fcc98a5bb9d96bf3057))
* **agent:** answer Codex questions in the projmux popup ([#1292](https://github.com/crevissepartners/projmux/issues/1292)) ([bc9f194](https://github.com/crevissepartners/projmux/commit/bc9f1941f2b5b9b2d1d324bfb971d0ff98330d8e))
* **agent:** answer Codex user-input questions with agent question ([#1286](https://github.com/crevissepartners/projmux/issues/1286)) ([ee7cdb1](https://github.com/crevissepartners/projmux/commit/ee7cdb18866c24b409417d47fc1970008dd20ba1))
* **agent:** apply --model and --effort to Codex agents ([#1268](https://github.com/crevissepartners/projmux/issues/1268)) ([7e621ef](https://github.com/crevissepartners/projmux/commit/7e621eff13f6dadd6f0a2f22816bc19e891400f0))
* **agent:** apply profile sandbox and approval to codex threads ([#1149](https://github.com/crevissepartners/projmux/issues/1149)) ([def8f87](https://github.com/crevissepartners/projmux/commit/def8f87bce3cf0fbdbf28137e47b721449210125))
* **agent:** backfill past Claude sessions from delivered message frames as estimated history ([#1269](https://github.com/crevissepartners/projmux/issues/1269)) ([c5243aa](https://github.com/crevissepartners/projmux/commit/c5243aa96f2ac13dbf66af460c92606e4a5f5d96))
* **agent:** change an agent's profile, instructions, model and effort with one relaunch ([#1326](https://github.com/crevissepartners/projmux/issues/1326)) ([e459eb6](https://github.com/crevissepartners/projmux/commit/e459eb6900edeb02a4bbf5f3fd5c7ccac1244123))
* **agent:** choose the model and effort when resuming an Agent ([#1315](https://github.com/crevissepartners/projmux/issues/1315)) ([df92ff0](https://github.com/crevissepartners/projmux/commit/df92ff0eeb31c7a5806a8ba7b726d6603aeefb88))
* **agent:** give Claude agents their project's label link rules ([#1318](https://github.com/crevissepartners/projmux/issues/1318)) ([28ca77e](https://github.com/crevissepartners/projmux/commit/28ca77e44ff69552d2d397ca5be3915a81b569c8))
* **agent:** give Codex agents the projmux guidance on fresh creates ([#1322](https://github.com/crevissepartners/projmux/issues/1322)) ([30a588d](https://github.com/crevissepartners/projmux/commit/30a588de7d003db89aaee0eb12a9a9e449783c9d))
* **agent:** give managed Claude agents a configurable projmux guidance prompt ([#1321](https://github.com/crevissepartners/projmux/issues/1321)) ([c4fc721](https://github.com/crevissepartners/projmux/commit/c4fc721e3271718a96124beff6890ae1fd74bd06))
* **agent:** hold a question for 15 minutes and make the window a setting ([#1133](https://github.com/crevissepartners/projmux/issues/1133)) ([5a4206f](https://github.com/crevissepartners/projmux/commit/5a4206fc64c12d721b1bc9445816c5b11409e020))
* **agent:** include isOther in agent question list JSON ([#1305](https://github.com/crevissepartners/projmux/issues/1305)) ([31563ff](https://github.com/crevissepartners/projmux/commit/31563ff4cb62b9a59f6e51fd9072a8bfea962fa9))
* **agent:** interrupt exact Claude turns from web-origin CLI ([#1311](https://github.com/crevissepartners/projmux/issues/1311)) ([a7baaff](https://github.com/crevissepartners/projmux/commit/a7baaff037c3034983dea0201eaa78f01a274c61))
* **agent:** launch agents from a named profile ([#1148](https://github.com/crevissepartners/projmux/issues/1148)) ([6700b9b](https://github.com/crevissepartners/projmux/commit/6700b9b484f81ec5c114e4775e351e1497c39073))
* **agent:** let a profile choose the provider when create agent omits --provider ([#1277](https://github.com/crevissepartners/projmux/issues/1277)) ([69e0755](https://github.com/crevissepartners/projmux/commit/69e0755e94e85d01d6abd06ec3e05a148c4566b9))
* **agent:** let operator input name its own client ([#1339](https://github.com/crevissepartners/projmux/issues/1339)) ([168c319](https://github.com/crevissepartners/projmux/commit/168c319cd77a82e5bcc76c23506220828a62a94e))
* **agent:** list Codex models with agent models ([#1270](https://github.com/crevissepartners/projmux/issues/1270)) ([b348ebb](https://github.com/crevissepartners/projmux/commit/b348ebb491991fb04d34a6cb6af24c32dc82db8c))
* **agent:** list the models projmux can launch Claude with ([#1195](https://github.com/crevissepartners/projmux/issues/1195)) ([c16b065](https://github.com/crevissepartners/projmux/commit/c16b0657c8df97e871d6361cafa53354e4298f30))
* **agentmessage:** record a payload digest in reclaim history lines ([#1312](https://github.com/crevissepartners/projmux/issues/1312)) ([2418838](https://github.com/crevissepartners/projmux/commit/241883885c0fe4e8b03709b88430aacbcf2c64c4))
* **agent:** persist the current Registry affiliation of older session history rows ([#1314](https://github.com/crevissepartners/projmux/issues/1314)) ([da7d66f](https://github.com/crevissepartners/projmux/commit/da7d66f07620ca5ef84d54870f1aae35f067610b))
* **agent:** pick how questions are answered, native by default or a projmux picker ([#1135](https://github.com/crevissepartners/projmux/issues/1135)) ([659d2cd](https://github.com/crevissepartners/projmux/commit/659d2cdff5e5854a059336dd2a4375007eca8e0f))
* **agent:** record Codex sessions and list them with agent sessions list ([#1295](https://github.com/crevissepartners/projmux/issues/1295)) ([de9f6ac](https://github.com/crevissepartners/projmux/commit/de9f6acb354ead920e8d828fc7b50727c4282c56))
* **agent:** record each session's project and list a project's sessions ([#1313](https://github.com/crevissepartners/projmux/issues/1313)) ([72fa5c4](https://github.com/crevissepartners/projmux/commit/72fa5c45a7800ac59f8016f1f340b28938a5deee))
* **agent:** record every Claude session an Agent runs and list them with agent sessions list ([#1237](https://github.com/crevissepartners/projmux/issues/1237)) ([ff3dc7f](https://github.com/crevissepartners/projmux/commit/ff3dc7ff0d6bf6bb6bae3c0cde41702fad1e174e))
* **agent:** record session history affiliation and list sessions by project ([72fa5c4](https://github.com/crevissepartners/projmux/commit/72fa5c45a7800ac59f8016f1f340b28938a5deee))
* **agent:** record the model an Agent was asked to run ([#1319](https://github.com/crevissepartners/projmux/issues/1319)) ([ed1ab63](https://github.com/crevissepartners/projmux/commit/ed1ab631200c493e310ba012d39f3fc21910dd7a))
* **agent:** record where each Agent setting came from ([#1323](https://github.com/crevissepartners/projmux/issues/1323)) ([f16859d](https://github.com/crevissepartners/projmux/commit/f16859d9384e5f1ab11d1c501cc0892229b07ced))
* **agent:** record who created an Agent when no pane chain proves it ([#1334](https://github.com/crevissepartners/projmux/issues/1334)) ([d4243b5](https://github.com/crevissepartners/projmux/commit/d4243b5b30e66ad62a01776f31fad5824aa54779))
* **agent:** record why a question closed and say whether the provider still asks it ([#1345](https://github.com/crevissepartners/projmux/issues/1345)) ([6f10757](https://github.com/crevissepartners/projmux/commit/6f1075759eb6be55a8c56a39dafb83dbc7c06b37))
* **agent:** relaunch an Agent with another model or effort on the same conversation ([#1317](https://github.com/crevissepartners/projmux/issues/1317)) ([7cd6cb1](https://github.com/crevissepartners/projmux/commit/7cd6cb13ad8f459786796c07ed81630d9b7d95e8))
* **agent:** reopen a question popup whose client left instead of handing the question back ([#1346](https://github.com/crevissepartners/projmux/issues/1346)) ([a4a2bf1](https://github.com/crevissepartners/projmux/commit/a4a2bf1d2b73223547728a848386f6b0b9c0dd10))
* **agent:** replay and resume-picker agents from their settings layers ([#1328](https://github.com/crevissepartners/projmux/issues/1328)) ([f415da8](https://github.com/crevissepartners/projmux/commit/f415da8dcea75f0619ba8e8f8af8f3b9d164e45d))
* **agent:** resume and relaunch agents from their profile and overrides ([#1324](https://github.com/crevissepartners/projmux/issues/1324)) ([07d4aca](https://github.com/crevissepartners/projmux/commit/07d4acad0689f52d90389c723cc338d94801d933))
* **agent:** warn when a message names a Claude Agent it was not sent from ([#1169](https://github.com/crevissepartners/projmux/issues/1169)) ([ff1a5c2](https://github.com/crevissepartners/projmux/commit/ff1a5c2b5f52b57d85f81267ebb9915eb5674544))
* **cli:** hide the persona spellings and the instructions attach and detach commands behind deprecation notices ([#1376](https://github.com/crevissepartners/projmux/issues/1376)) ([ab2bcc6](https://github.com/crevissepartners/projmux/commit/ab2bcc6945a53897d5a57e4bd23c6627b7f639a7))
* **cli:** manage named agent profiles ([#1144](https://github.com/crevissepartners/projmux/issues/1144)) ([6247f6d](https://github.com/crevissepartners/projmux/commit/6247f6d52cd5c284ff8f61c98c89b5d7a6a1fef4))
* **cli:** rename agent persona commands to instructions ([#1139](https://github.com/crevissepartners/projmux/issues/1139)) ([75be576](https://github.com/crevissepartners/projmux/commit/75be576056c88634ec4139dae8ffa7a7b160138b))
* **config:** accept agent question windows up to one day ([#1372](https://github.com/crevissepartners/projmux/issues/1372)) ([d898034](https://github.com/crevissepartners/projmux/commit/d8980344316f24e08ae7d0dfa6ae4c3f603689cc))
* **config:** add a central default for the new AI window mode ([#1141](https://github.com/crevissepartners/projmux/issues/1141)) ([915b638](https://github.com/crevissepartners/projmux/commit/915b638d49fcf0718cc2fcc41d9f543cb15c919a))
* **config:** let project link rules use URL lists, named URLs and project variables ([#1320](https://github.com/crevissepartners/projmux/issues/1320)) ([8ebb952](https://github.com/crevissepartners/projmux/commit/8ebb952050f8e8772041d95b2759d3f2a3de8271))
* **config:** seed a central statusbar default layer from the TUI files once ([#1142](https://github.com/crevissepartners/projmux/issues/1142)) ([df7f9d3](https://github.com/crevissepartners/projmux/commit/df7f9d3cfb547086a287bfc2bbd3262bb0d40182))
* **config:** set locale and agent question answering from the command line ([#1143](https://github.com/crevissepartners/projmux/issues/1143)) ([1d60188](https://github.com/crevissepartners/projmux/commit/1d60188cae35e82e5bfe59be8176eaed009cfb00))
* **config:** store per-project label link rules ([a7a653c](https://github.com/crevissepartners/projmux/commit/a7a653c68184be963bd19758cf65c5f0551a0c0f))
* **delete:** record who ran each explicit deletion ([#1152](https://github.com/crevissepartners/projmux/issues/1152)) ([f654987](https://github.com/crevissepartners/projmux/commit/f6549878fcf52f6953fd64899db9fc67c0bd0548))
* **diagnostics:** break config apply's Registry lock hold down by step ([#1336](https://github.com/crevissepartners/projmux/issues/1336)) ([233bffd](https://github.com/crevissepartners/projmux/commit/233bffd4381fadcc7a5e9a51c04c7ca5b78a0788))
* **diagnostics:** record each Claude registration step and why it stopped ([#1333](https://github.com/crevissepartners/projmux/issues/1333)) ([0b10637](https://github.com/crevissepartners/projmux/commit/0b10637c70e293cda413aa70f1c4f15c693a7f7c))
* **diagnostics:** record who held the Registry lock and for how long ([#1327](https://github.com/crevissepartners/projmux/issues/1327)) ([a0ceb0e](https://github.com/crevissepartners/projmux/commit/a0ceb0edb7fc53526ba405ad227c46f1d2ecfca1))
* **get:** report unobserved resources as unknown and stop offering start for them ([#1335](https://github.com/crevissepartners/projmux/issues/1335)) ([254fe62](https://github.com/crevissepartners/projmux/commit/254fe62d1ef884cc0f7c529eec43e6d028a17970))
* **notify:** show Codex replies and failed turns in notifications ([#1273](https://github.com/crevissepartners/projmux/issues/1273)) ([a3a176a](https://github.com/crevissepartners/projmux/commit/a3a176a651bf16040bf6e11d16f69253eadd9307))
* **profile:** apply Profile sandbox and approval on every Codex lane ([#1271](https://github.com/crevissepartners/projmux/issues/1271)) ([ba8dce3](https://github.com/crevissepartners/projmux/commit/ba8dce3fe00b03ca3e5aa71a7a57f09bce2a162c))
* **profile:** keep profiles as files only and drop the built-in readonly profile ([#1370](https://github.com/crevissepartners/projmux/issues/1370)) ([39d5333](https://github.com/crevissepartners/projmux/commit/39d5333569b8802cbd860f5fe0c95c6f677f45f2))
* **profile:** let a profile name its provider and refuse the roles of an invalid profile ([#1274](https://github.com/crevissepartners/projmux/issues/1274)) ([da45c53](https://github.com/crevissepartners/projmux/commit/da45c53ad7ccccd40f4446080d7f4a12ad706b88))
* **settings:** choose how agent questions are answered and how long they wait ([#1136](https://github.com/crevissepartners/projmux/issues/1136)) ([24b9e1d](https://github.com/crevissepartners/projmux/commit/24b9e1da6ccc923d02a904b902a3003bb2255671))


### Bug Fixes

* **agent:** accept a turn write on a Codex thread left in system-error ([#1174](https://github.com/crevissepartners/projmux/issues/1174)) ([da6d81b](https://github.com/crevissepartners/projmux/commit/da6d81b36de65d1de7f9dab43353f5e054799930))
* **agent:** add an uncommitted audit line for an answer that did not take effect ([#1308](https://github.com/crevissepartners/projmux/issues/1308)) ([0ced823](https://github.com/crevissepartners/projmux/commit/0ced823fe10f49282711ccfd73475c57957c3cdf))
* **agent:** close a Codex question when its turn ends and join its waiter ([#1304](https://github.com/crevissepartners/projmux/issues/1304)) ([e48f298](https://github.com/crevissepartners/projmux/commit/e48f29806ca351d0a4c64bdd6815d23c59bab2c6))
* **agent:** explain Codex instruction limits ([#1279](https://github.com/crevissepartners/projmux/issues/1279)) ([38d45c8](https://github.com/crevissepartners/projmux/commit/38d45c8d6467aa3526df51655e354a20ecdaa6de))
* **agent:** judge a relaunch self target by the caller's process chain ([#1375](https://github.com/crevissepartners/projmux/issues/1375)) ([1f7c97b](https://github.com/crevissepartners/projmux/commit/1f7c97b8f96d4a8bbdd762150a96fa9901a8ae19))
* **agent:** keep a Claude registration alive when its SessionStart hook stops waiting ([#1181](https://github.com/crevissepartners/projmux/issues/1181)) ([d042738](https://github.com/crevissepartners/projmux/commit/d042738839432e873850f50486ea60fa2ebe3c34))
* **agent:** keep a native Claude prompt waiting past thirty minutes while its transcript shows it open ([#1205](https://github.com/crevissepartners/projmux/issues/1205)) ([5eb0402](https://github.com/crevissepartners/projmux/commit/5eb040215a3a33aee3fb8de0d34520a783d6ab00))
* **agent:** keep a relaunched Agent's Pane name ([#1347](https://github.com/crevissepartners/projmux/issues/1347)) ([e2e25b0](https://github.com/crevissepartners/projmux/commit/e2e25b062c98988533ee4b78e00f536cc70d1b83))
* **agent:** keep a reply-only Agent reply-only across resume and relaunch ([#1380](https://github.com/crevissepartners/projmux/issues/1380)) ([5eff65a](https://github.com/crevissepartners/projmux/commit/5eff65af4cab55b44dcce2b18591cbb5e06f0e41))
* **agent:** keep long Codex turns and waits from reading as unknown ([#1281](https://github.com/crevissepartners/projmux/issues/1281)) ([f5ef2cb](https://github.com/crevissepartners/projmux/commit/f5ef2cb52b42ffb1b5b0e67ff41fb44ee6074da2))
* **agent:** keep reply correlation across a relaunch into the same conversation ([#1329](https://github.com/crevissepartners/projmux/issues/1329)) ([0b27a1c](https://github.com/crevissepartners/projmux/commit/0b27a1cbf50cb994d861e670cf228dba0e1c638f))
* **agent:** list Codex approval requests sent before the observer attached ([#1309](https://github.com/crevissepartners/projmux/issues/1309)) ([7997919](https://github.com/crevissepartners/projmux/commit/799791945b3c07872226e6ad8934a9cf5408ff58))
* **agent:** lower Agents a Project stop interrupted to Offline within the stop ([#1368](https://github.com/crevissepartners/projmux/issues/1368)) ([561997e](https://github.com/crevissepartners/projmux/commit/561997e6c9ada4bcb58cbf2bac13aa843822215e))
* **agent:** lower Agents whose Session was killed to Offline on window-unlinked ([#1369](https://github.com/crevissepartners/projmux/issues/1369)) ([3c03060](https://github.com/crevissepartners/projmux/commit/3c03060bcf2990ee93f2f47838450621225f0ceb))
* **agent:** name a resumed Agent's new Pane &lt;agent&gt;-pane when no old Pane row is left ([#1379](https://github.com/crevissepartners/projmux/issues/1379)) ([43e4012](https://github.com/crevissepartners/projmux/commit/43e401260301480c301480277b5a45ba28bfec27))
* **agent:** name each broker reply refusal by its own cause ([#1332](https://github.com/crevissepartners/projmux/issues/1332)) ([c4428a1](https://github.com/crevissepartners/projmux/commit/c4428a1e1c0124e9089807c96d71de921b63f37b))
* **agent:** name the changed fact when a create activation binding is refused ([#1167](https://github.com/crevissepartners/projmux/issues/1167)) ([76b3fe3](https://github.com/crevissepartners/projmux/commit/76b3fe3fd98e6813a72c638292f20c9cf278f8be))
* **agent:** open the question popup on the terminal you are looking at ([#1147](https://github.com/crevissepartners/projmux/issues/1147)) ([1be46f5](https://github.com/crevissepartners/projmux/commit/1be46f543198b00bdb3b26e094ae305ccc5f80b8))
* **agent:** permit a dialogue reply to a message received before the replier was relaunched ([#1364](https://github.com/crevissepartners/projmux/issues/1364)) ([e6ce087](https://github.com/crevissepartners/projmux/commit/e6ce0871d03c5a39d8ad6db4828a4ef19750f32a))
* **agent:** permit a dialogue reply to a sender relaunched into the same conversation ([#1349](https://github.com/crevissepartners/projmux/issues/1349)) ([4fbb6c9](https://github.com/crevissepartners/projmux/commit/4fbb6c927084cfd469be01aafd5ee31d56b3bc9c))
* **agent:** point the unconfirmed activation diagnostic at a command the CLI accepts ([#1173](https://github.com/crevissepartners/projmux/issues/1173)) ([1f127c8](https://github.com/crevissepartners/projmux/commit/1f127c800e2a943e1304ccdfd2f8b402e0dc2de4))
* **agent:** read question records closed with any well-formed reason ([#1344](https://github.com/crevissepartners/projmux/issues/1344)) ([d72e118](https://github.com/crevissepartners/projmux/commit/d72e118b895ea8f6f91ec00bb4af5c98a4854bd2))
* **agent:** refuse a permission answer whose audit line cannot be written ([#1299](https://github.com/crevissepartners/projmux/issues/1299)) ([82ee2fa](https://github.com/crevissepartners/projmux/commit/82ee2fa9adc3d7bd954eff32a37732995b28c27f))
* **agent:** register a Claude session even when its SessionStart hook is cancelled before the helper starts ([#1235](https://github.com/crevissepartners/projmux/issues/1235)) ([c7f7561](https://github.com/crevissepartners/projmux/commit/c7f7561a0102a6014383acda38396b0483e0bb36))
* **agent:** release the session history lock before fsync so concurrent appends stop timing out ([#1272](https://github.com/crevissepartners/projmux/issues/1272)) ([ac36ff2](https://github.com/crevissepartners/projmux/commit/ac36ff20b8bc83faf70a1b463ae733203e9fc639))
* **agent:** remove temp files a crashed approval write left and say how an interrupted answer ended ([#1343](https://github.com/crevissepartners/projmux/issues/1343)) ([439963e](https://github.com/crevissepartners/projmux/commit/439963e94927d248f1967d193bf5df4a731a3f11))
* **agent:** remove temp files a crashed question or message write left ([#1353](https://github.com/crevissepartners/projmux/issues/1353)) ([c301838](https://github.com/crevissepartners/projmux/commit/c301838ec67a353e96a5fdbc8538450ac4d6692d))
* **agent:** treat an approval record already in place as taken effect when its directory sync fails ([#1337](https://github.com/crevissepartners/projmux/issues/1337)) ([639791e](https://github.com/crevissepartners/projmux/commit/639791e9d81f7608cd811152d62de2591d745378))
* **agent:** wrap a long question in the question picker ([#1145](https://github.com/crevissepartners/projmux/issues/1145)) ([f88ac2c](https://github.com/crevissepartners/projmux/commit/f88ac2cb7b5fd1bb128f9b6034d2c0e3be75e849))
* **attach:** resolve attach project references by uid, name, or claimed root ([#1351](https://github.com/crevissepartners/projmux/issues/1351)) ([5afaa29](https://github.com/crevissepartners/projmux/commit/5afaa29d1b894adbebc69846a2fa913c1e071dfb))
* **attention:** detect the visible pane with a tmux format that exists ([#1154](https://github.com/crevissepartners/projmux/issues/1154)) ([733eec4](https://github.com/crevissepartners/projmux/commit/733eec461be578b19035fbdf5c2e6de61b18a585))
* **build:** stream the Go file list to gofmt instead of one shell argument ([#1267](https://github.com/crevissepartners/projmux/issues/1267)) ([7753c0a](https://github.com/crevissepartners/projmux/commit/7753c0aee54539a919ab6dacf85c470a09ed6228))
* **ci:** pin ShellCheck v0.11.0 so the policy gate fits in CI memory ([#1298](https://github.com/crevissepartners/projmux/issues/1298)) ([b78f28b](https://github.com/crevissepartners/projmux/commit/b78f28b488c006d6cdc62f2401d016c602bda4ec))
* **cli:** answer &lt;parent&gt; -- help with a usage error on every parent ([#1293](https://github.com/crevissepartners/projmux/issues/1293)) ([40384a2](https://github.com/crevissepartners/projmux/commit/40384a2c9fa6ebffd081ea0dd45d8decd8e11c27))
* **cli:** answer a parent help verb followed by more tokens with the parent help ([#1276](https://github.com/crevissepartners/projmux/issues/1276)) ([26a1988](https://github.com/crevissepartners/projmux/commit/26a1988ebc52f3b8dc15f688b0138e86f35277d3))
* **cli:** answer the help verb on every public parent route ([#1259](https://github.com/crevissepartners/projmux/issues/1259)) ([28bd271](https://github.com/crevissepartners/projmux/commit/28bd2719e1b85f78d41c8bfb89e4dec2c204719f))
* **cli:** decide failure output, exit code, and journal kind in one place ([#1223](https://github.com/crevissepartners/projmux/issues/1223)) ([f265e12](https://github.com/crevissepartners/projmux/commit/f265e12062f5de2d52b4c2ecf3539345ecf58240))
* **cli:** declare only the output modes and flag spellings the parser takes ([#1234](https://github.com/crevissepartners/projmux/issues/1234)) ([a1791b1](https://github.com/crevissepartners/projmux/commit/a1791b1d5730029341655580ae5d73a2bd6cfc88))
* **cli:** declare the pin project and runtime tag verbs as catalog children ([#1263](https://github.com/crevissepartners/projmux/issues/1263)) ([e336802](https://github.com/crevissepartners/projmux/commit/e336802e6fcca2c356146d3bb110485c2adecd51))
* **cli:** declare the switch dispatch verbs as catalog children of switch ([#1260](https://github.com/crevissepartners/projmux/issues/1260)) ([5a65d1a](https://github.com/crevissepartners/projmux/commit/5a65d1abfde31d705d80e6caf7dcd57afb7b63d7))
* **cli:** drop the project operand switch never accepted and exit 2 for it ([#1216](https://github.com/crevissepartners/projmux/issues/1216)) ([9ae1347](https://github.com/crevissepartners/projmux/commit/9ae13473663ec3d5dde9d84e4d1230733303d2ce))
* **cli:** exit 2 on flag errors in agent, diagnostics, and update routes ([#1178](https://github.com/crevissepartners/projmux/issues/1178)) ([06e9fe6](https://github.com/crevissepartners/projmux/commit/06e9fe6018def98e07ac0ede9713e3cb0d5552a6))
* **cli:** exit 2 on flag errors in hook, pin, attention, and resource routes ([#1182](https://github.com/crevissepartners/projmux/issues/1182)) ([daefa8b](https://github.com/crevissepartners/projmux/commit/daefa8b340f68a58865e725ec5e95999604e6ab0))
* **cli:** exit 2 on flag errors in runtime, window, switch, and setup routes ([#1180](https://github.com/crevissepartners/projmux/issues/1180)) ([1a2ab9b](https://github.com/crevissepartners/projmux/commit/1a2ab9b739f52ad04cc80a5ea61e93852e9da96d))
* **cli:** exit 2 on the remaining flag errors and guard every public parser ([#1193](https://github.com/crevissepartners/projmux/issues/1193)) ([617a57c](https://github.com/crevissepartners/projmux/commit/617a57c66b80aff7200896cd235582207fb3eb21))
* **cli:** exit 2 when a public route gets leftover arguments or an unknown subcommand ([#1200](https://github.com/crevissepartners/projmux/issues/1200)) ([a6faaeb](https://github.com/crevissepartners/projmux/commit/a6faaeb1996277636d6d7dc5cb3bbfee6ecf8d25))
* **cli:** exit 2 when version gets an unknown flag or argument ([#1213](https://github.com/crevissepartners/projmux/issues/1213)) ([69beeb5](https://github.com/crevissepartners/projmux/commit/69beeb5cbb66e026f857416f38cbeaac56ecf97a))
* **cli:** hold alternation parent usage lines to each child's usage ([#1229](https://github.com/crevissepartners/projmux/issues/1229)) ([e20f072](https://github.com/crevissepartners/projmux/commit/e20f0724605b10390992cc57f6eba933f247e4e2))
* **cli:** keep the subprocess cause on tmux failures instead of cutting it by hand ([#1228](https://github.com/crevissepartners/projmux/issues/1228)) ([b05bd52](https://github.com/crevissepartners/projmux/commit/b05bd52ec97dd810e96ed8c55125fe07dad32b0c))
* **cli:** list every flag a public route's parser registers in its synopsis ([#1255](https://github.com/crevissepartners/projmux/issues/1255)) ([4de252f](https://github.com/crevissepartners/projmux/commit/4de252f539fd6f7482f2f8938d360c32a3f92c9d))
* **cli:** list the pin project migrate verb in route help ([#1177](https://github.com/crevissepartners/projmux/issues/1177)) ([a7ec459](https://github.com/crevissepartners/projmux/commit/a7ec45909b4f3e7253a18940a76d30e241a09bf7))
* **cli:** make a handler help verb print the same catalog help as --help ([#1245](https://github.com/crevissepartners/projmux/issues/1245)) ([487bd7a](https://github.com/crevissepartners/projmux/commit/487bd7a18ffd19cb6e4661c8420c3f927a1ca7cc))
* **cli:** make handler usage lines and hints match what the parser accepts ([#1236](https://github.com/crevissepartners/projmux/issues/1236)) ([154a313](https://github.com/crevissepartners/projmux/commit/154a313e4ac7bd0fafaccded7f51284f05e5e28a))
* **cli:** make parent usage lines and flagless routes say what each route accepts ([#1225](https://github.com/crevissepartners/projmux/issues/1225)) ([bdede5f](https://github.com/crevissepartners/projmux/commit/bdede5fd8f713af0605c0eef4240486ac2bff55e))
* **cli:** name only existing routes in public rejection reasons and hints ([#1250](https://github.com/crevissepartners/projmux/issues/1250)) ([ecd0155](https://github.com/crevissepartners/projmux/commit/ecd0155520e1ebac17763ed43730259f873b2d0a))
* **cli:** print a flag parse error's reason once and its usage at most once ([#1232](https://github.com/crevissepartners/projmux/issues/1232)) ([81768a3](https://github.com/crevissepartners/projmux/commit/81768a349bc45e8346f59eb69ab1fd141be76eac))
* **cli:** print a hidden route's flag parse reason once and never reprint a reported failure from focus ([#1246](https://github.com/crevissepartners/projmux/issues/1246)) ([d35df81](https://github.com/crevissepartners/projmux/commit/d35df81b6bab5c48406b824c9608225c6363932e))
* **cli:** print only the rejected route's usage from the ai handlers ([#1239](https://github.com/crevissepartners/projmux/issues/1239)) ([b7e911c](https://github.com/crevissepartners/projmux/commit/b7e911c807f6304bcfa08a02798cdd9ff3014759))
* **cli:** print the catalog usage instead of the flag defaults on a flag parse error ([#1280](https://github.com/crevissepartners/projmux/issues/1280)) ([11cbe6f](https://github.com/crevissepartners/projmux/commit/11cbe6fcf0f2165d34f57c27a4aa87288354c11d))
* **cli:** print the message when a wrapped subprocess exit error ends a command ([#1204](https://github.com/crevissepartners/projmux/issues/1204)) ([1984eda](https://github.com/crevissepartners/projmux/commit/1984eda5c9eb0718252357c01d66847e0e5ff689))
* **cli:** refuse invalid create workspace flag values with the usage exit code ([#1265](https://github.com/crevissepartners/projmux/issues/1265)) ([acad7f2](https://github.com/crevissepartners/projmux/commit/acad7f23a6d4d5ef5c51f5a285c57554e07e9ddb))
* **cli:** refuse invalid flag values with the usage exit code ([#1264](https://github.com/crevissepartners/projmux/issues/1264)) ([38273b5](https://github.com/crevissepartners/projmux/commit/38273b5bdfa142647540a374e125d82995e56064))
* **cli:** reject unknown flags that attention, hook trust, and runtime stop read as arguments ([#1199](https://github.com/crevissepartners/projmux/issues/1199)) ([b30f521](https://github.com/crevissepartners/projmux/commit/b30f521f243c674d2414d689e921abd6c4b40488))
* **cli:** render every handler usage from the catalog and name flag sets after their route ([#1242](https://github.com/crevissepartners/projmux/issues/1242)) ([23a8d97](https://github.com/crevissepartners/projmux/commit/23a8d9777e03c6394dd19b728b600939e8121a4c))
* **cli:** say instructions in the messages the instructions commands print ([#1378](https://github.com/crevissepartners/projmux/issues/1378)) ([db31fca](https://github.com/crevissepartners/projmux/commit/db31fcab7eef6144a34e4981695c5a351c6f913b))
* **cli:** show each child's usage line in a parent's help ([#1257](https://github.com/crevissepartners/projmux/issues/1257)) ([3a17cbb](https://github.com/crevissepartners/projmux/commit/3a17cbb7fd861729a23d7cddf91a5984da46b12e))
* **cli:** show the operands hook trust, delete notification, and attention window accept ([#1212](https://github.com/crevissepartners/projmux/issues/1212)) ([7ffab81](https://github.com/crevissepartners/projmux/commit/7ffab81ea26891608d03e3c50b3a57bd430da04b))
* **codex:** bound daemon start when the daemon keeps its output pipes open ([#1202](https://github.com/crevissepartners/projmux/issues/1202)) ([9a71ba9](https://github.com/crevissepartners/projmux/commit/9a71ba90ef13f37162f9efd3c9253c4c06f5b3e9))
* **codex:** bound drain control across broker versions ([#1168](https://github.com/crevissepartners/projmux/issues/1168)) ([ae72874](https://github.com/crevissepartners/projmux/commit/ae7287433332fed3841a32bee909144bff341d42))
* **codex:** restore authority for new worker message routes ([#1310](https://github.com/crevissepartners/projmux/issues/1310)) ([7ec3c7b](https://github.com/crevissepartners/projmux/commit/7ec3c7ba4d7861d946d777619add4f9888bfaded))
* **config:** exit 2 on flag errors in config edit, render, and apply ([#1170](https://github.com/crevissepartners/projmux/issues/1170)) ([59da48c](https://github.com/crevissepartners/projmux/commit/59da48ca9f2741a6b192c29441bfc5d73f095f51))
* **config:** exit 2 when config locale --set names an unsupported locale ([#1175](https://github.com/crevissepartners/projmux/issues/1175)) ([3ee5a7f](https://github.com/crevissepartners/projmux/commit/3ee5a7fe3b18d098c4f47fb13cc5078148642b1d))
* **config:** refuse to resolve config and state paths without HOME or an absolute XDG directory ([#1285](https://github.com/crevissepartners/projmux/issues/1285)) ([eceabec](https://github.com/crevissepartners/projmux/commit/eceabec559ce02bddd3f33bc994907ca0ec40656))
* **config:** reject an unknown AI mode in config edit --set ([#1185](https://github.com/crevissepartners/projmux/issues/1185)) ([60b4b9a](https://github.com/crevissepartners/projmux/commit/60b4b9ab9d0e0fbbba74ee0dadad3f16b3bbba61))
* **config:** resolve the config home in one place so a blank XDG_CONFIG_HOME falls back to ~/.config everywhere ([#1233](https://github.com/crevissepartners/projmux/issues/1233)) ([ffed04a](https://github.com/crevissepartners/projmux/commit/ffed04aa8d2ca6cbe26d3b50b5d56ffb3c91ecdb))
* **config:** treat a relative XDG base directory as unset, as the XDG spec requires ([#1282](https://github.com/crevissepartners/projmux/issues/1282)) ([a0b29c2](https://github.com/crevissepartners/projmux/commit/a0b29c231a3886dae0c8967d0b04a84f737e3544))
* **config:** write the app tmux config where create reads it under XDG_CONFIG_HOME ([#1191](https://github.com/crevissepartners/projmux/issues/1191)) ([ce6eb8c](https://github.com/crevissepartners/projmux/commit/ce6eb8c71bc314b543c450f123addaf1cdc96383))
* **controller:** treat a target a concurrent writer already moved to the planned value as converged, not drifted ([#1241](https://github.com/crevissepartners/projmux/issues/1241)) ([2733971](https://github.com/crevissepartners/projmux/commit/2733971161ae020fc495340d3c4323ee5b977044))
* **create:** clear a create-operation lease only while it still holds our marker ([#1190](https://github.com/crevissepartners/projmux/issues/1190)) ([079f8e4](https://github.com/crevissepartners/projmux/commit/079f8e46644694fe2930798c6262a48e867d6897))
* **describe:** quote label and annotation keys and values that carry control characters ([#1342](https://github.com/crevissepartners/projmux/issues/1342)) ([10e17ce](https://github.com/crevissepartners/projmux/commit/10e17ce18135e33ebb1d643475e466f9548f3afa))
* **diagnostics:** name the command on every catalog route outcome ([#1163](https://github.com/crevissepartners/projmux/issues/1163)) ([b3ad9a5](https://github.com/crevissepartners/projmux/commit/b3ad9a516d6b6096f5adc67e2cbcfcc70245cde4))
* **diagnostics:** stop journaling a help request as a state change ([#1262](https://github.com/crevissepartners/projmux/issues/1262)) ([46a39c8](https://github.com/crevissepartners/projmux/commit/46a39c8bdb08a6143ab56178a03407ba9439d249))
* **focus:** print a failed focus once ([#1209](https://github.com/crevissepartners/projmux/issues/1209)) ([7830df5](https://github.com/crevissepartners/projmux/commit/7830df56dfd187ef051d9e36632573e3fc0e00da))
* **get:** observe the projmux app server when views run outside tmux ([#1331](https://github.com/crevissepartners/projmux/issues/1331)) ([495a4ca](https://github.com/crevissepartners/projmux/commit/495a4ca258f123542f7695b105afe2328fc1319c))
* **hooks:** die by a forwarded termination signal before the hook runner returns ([#1266](https://github.com/crevissepartners/projmux/issues/1266)) ([e65e79b](https://github.com/crevissepartners/projmux/commit/e65e79b9ec2b0118542a77efe0e88a287cc4a809))
* **hooks:** kill a timed-out hook's whole process group so its children do not outlive it ([#1254](https://github.com/crevissepartners/projmux/issues/1254)) ([0fcb84b](https://github.com/crevissepartners/projmux/commit/0fcb84b4bdfb0bc7363b67ecb0c6ee1438ef3ab3))
* **hooks:** run the send-noti hook to completion before a short-lived notification command exits ([#1251](https://github.com/crevissepartners/projmux/issues/1251)) ([f3d19cf](https://github.com/crevissepartners/projmux/commit/f3d19cfac22c71c8b8e122519b3b06bd676e0dda))
* **hooks:** say which sessions a parent project config applies to when trust, untrust, or edit runs from a subdirectory ([#1256](https://github.com/crevissepartners/projmux/issues/1256)) ([3e1b0d4](https://github.com/crevissepartners/projmux/commit/3e1b0d49ea665cc8b0e0e8791523c4f8b40b2fbf))
* **hooks:** show when a parent project config does not apply to sessions created in the current directory ([#1253](https://github.com/crevissepartners/projmux/issues/1253)) ([1a5eb83](https://github.com/crevissepartners/projmux/commit/1a5eb83f59909c218863ed61217f83270d1c6be7))
* **hooks:** treat a null stdin as non-interactive for hook trust and delete confirmation ([#1249](https://github.com/crevissepartners/projmux/issues/1249)) ([16233d1](https://github.com/crevissepartners/projmux/commit/16233d115aae5a89fb1fa97c151877ba531990ff))
* **materialize:** count the server a rollback's own last-session kill ended as the absence it wanted ([c5a0c5c](https://github.com/crevissepartners/projmux/commit/c5a0c5ca91a6e82f16d54642f37cf2f3a0b0e8d1))
* **materialize:** record the runtime id of a session's first pane ([#1338](https://github.com/crevissepartners/projmux/issues/1338)) ([68689de](https://github.com/crevissepartners/projmux/commit/68689de2cc415105ccf26f9d7e559d8feef54d18))
* **materialize:** stop warning after a rollback ended its own server ([#1340](https://github.com/crevissepartners/projmux/issues/1340)) ([f403fa0](https://github.com/crevissepartners/projmux/commit/f403fa03d21ae0f9fda8b9c6ca4ab04ade52f838))
* **materialize:** treat the server a rollback's own kill ended as absence ([#1287](https://github.com/crevissepartners/projmux/issues/1287)) ([c5a0c5c](https://github.com/crevissepartners/projmux/commit/c5a0c5ca91a6e82f16d54642f37cf2f3a0b0e8d1))
* **metadata:** name the holder and the wait on a registry lock timeout ([#1166](https://github.com/crevissepartners/projmux/issues/1166)) ([6447ca6](https://github.com/crevissepartners/projmux/commit/6447ca6a68b83c85198862868276f6bb5c2651fa))
* **metadata:** remove temp files a killed registry write left ([#1358](https://github.com/crevissepartners/projmux/issues/1358)) ([852265b](https://github.com/crevissepartners/projmux/commit/852265b360a37c63456e82a77178f15fd16f5fb6))
* **notify:** fall back to a short socket root when TMPDIR is long ([#1186](https://github.com/crevissepartners/projmux/issues/1186)) ([ffbd233](https://github.com/crevissepartners/projmux/commit/ffbd233b0b48941949227f3a3046b5c54eccc5a3))
* **picker:** keep the whole cycle command when the binary path contains a parenthesis ([#1208](https://github.com/crevissepartners/projmux/issues/1208)) ([e31fb6e](https://github.com/crevissepartners/projmux/commit/e31fb6eaf0d6632492ba9db5cbf4ae31653ace32))
* **question:** keep a waiting projmux question input required past thirty minutes ([#1198](https://github.com/crevissepartners/projmux/issues/1198)) ([68dfa67](https://github.com/crevissepartners/projmux/commit/68dfa677db2e32d4900efe7347e019415f1b5916))
* **question:** show an Agent waiting on a projmux question as input required ([#1194](https://github.com/crevissepartners/projmux/issues/1194)) ([a4a4aef](https://github.com/crevissepartners/projmux/commit/a4a4aef87d84dca9f93c8b46c36fe3fd93ad7b0a))
* **question:** stabilize way-two popup answer lifecycle ([#1138](https://github.com/crevissepartners/projmux/issues/1138)) ([a9e651b](https://github.com/crevissepartners/projmux/commit/a9e651bb525a65c41eb2858c54ecda61eaa48d00))
* **release:** ship third-party license notices in release archives and npm platform packages ([#1373](https://github.com/crevissepartners/projmux/issues/1373)) ([3e92a9a](https://github.com/crevissepartners/projmux/commit/3e92a9a689a0fabea1774a856f7505315409fa05))
* **runtime:** treat an absence target a concurrent writer already removed as converged, not drifted ([#1252](https://github.com/crevissepartners/projmux/issues/1252)) ([cda6dd4](https://github.com/crevissepartners/projmux/commit/cda6dd4ac681ee9e2f1d5b4d5b7b4d4def11b8ae))
* **settings:** cap the agent question hook at seven days ([#1137](https://github.com/crevissepartners/projmux/issues/1137)) ([211cef4](https://github.com/crevissepartners/projmux/commit/211cef414eb07983122a06f9b1d9b89aa101264a))
* **settings:** show the locale config file under ~ like the other Settings path rows ([#1258](https://github.com/crevissepartners/projmux/issues/1258)) ([7f48e7a](https://github.com/crevissepartners/projmux/commit/7f48e7aaeb4e889dfeba9e3c7220c7f1ed481854))
* **settings:** show the resolved config file path for the locale source and AI providers rows ([#1243](https://github.com/crevissepartners/projmux/issues/1243)) ([f29fd65](https://github.com/crevissepartners/projmux/commit/f29fd65b55a9b1930d031dff060eeff1709943e2))
* **shell:** let shell re-enter a ControlSession that is already converged ([#1248](https://github.com/crevissepartners/projmux/issues/1248)) ([307dba9](https://github.com/crevissepartners/projmux/commit/307dba97d077fe1f5deda5126035ec4f63724378))
* **start:** bring up the app server when a project starts with none running ([#1341](https://github.com/crevissepartners/projmux/issues/1341)) ([39f79e5](https://github.com/crevissepartners/projmux/commit/39f79e581f31a1a1ee03bf869083bf900533691a))
* **state:** keep concurrent preview selection updates from dropping each other's rows ([#1211](https://github.com/crevissepartners/projmux/issues/1211)) ([a3c68c5](https://github.com/crevissepartners/projmux/commit/a3c68c5519cc224958982617c51ebd1264532db2))
* **state:** keep concurrent tag and pin updates from dropping each other's changes ([#1224](https://github.com/crevissepartners/projmux/issues/1224)) ([fcdcf01](https://github.com/crevissepartners/projmux/commit/fcdcf01ef8e20a69094df612deb8523b60c4952e))
* **state:** reclaim temp files a killed projmux writer left behind ([#1203](https://github.com/crevissepartners/projmux/issues/1203)) ([0e8418c](https://github.com/crevissepartners/projmux/commit/0e8418cd117110d0e482dd546280a9a06a2ecde1))
* **statusbar:** stop passing a tmux variable that does not exist to the click dispatcher ([#1192](https://github.com/crevissepartners/projmux/issues/1192)) ([7c1877e](https://github.com/crevissepartners/projmux/commit/7c1877ea954c838e397750d2290d1ba4fab43d59))
* **status:** read the git segment without taking the index lock ([#1176](https://github.com/crevissepartners/projmux/issues/1176)) ([cf8cc63](https://github.com/crevissepartners/projmux/commit/cf8cc63f26c9895292ce81c178edadb7dc373fc5))
* **test:** count an unreaped zombie as an ended container in the docker workspace contract ([#1302](https://github.com/crevissepartners/projmux/issues/1302)) ([8dddc12](https://github.com/crevissepartners/projmux/commit/8dddc1205f1012e2b11add2c74959777316e2efb))
* **test:** let docker suites see the checkout when the daemon runs outside the job container ([#1288](https://github.com/crevissepartners/projmux/issues/1288)) ([2571767](https://github.com/crevissepartners/projmux/commit/2571767d728348e100b0db3439db9e80677dd769))
* **test:** remove workspace volumes that killed runs left behind before staging a new one ([#1294](https://github.com/crevissepartners/projmux/issues/1294)) ([b970951](https://github.com/crevissepartners/projmux/commit/b970951600b981201bdb7d5e61be6c67588b3f35))
* **test:** run e2e without a host Go toolchain when the daemon runs outside the job container ([#1290](https://github.com/crevissepartners/projmux/issues/1290)) ([b3991b2](https://github.com/crevissepartners/projmux/commit/b3991b24a8d79dbed6cbc9c4f71394de9a369ecc))
* **tmux:** accept never-attached sessions in the ephemeral session inventory ([#1354](https://github.com/crevissepartners/projmux/issues/1354)) ([f707e64](https://github.com/crevissepartners/projmux/commit/f707e64c9f833358cdb542780d0c8d25731e6d39))
* **tmux:** keep format fields intact when the caller has no UTF-8 locale ([#1348](https://github.com/crevissepartners/projmux/issues/1348)) ([ad38311](https://github.com/crevissepartners/projmux/commit/ad3831147c91628a46196d832bb697fe3bf0957f))
* **usage:** collect each adapter once per window across concurrent refreshes ([#1359](https://github.com/crevissepartners/projmux/issues/1359)) ([2d5e986](https://github.com/crevissepartners/projmux/commit/2d5e98637bff16a88772780c7cc57348747cf394))
* **usage:** leave no goroutine, descriptor, or thread behind when a state lock wait times out ([#1361](https://github.com/crevissepartners/projmux/issues/1361)) ([f97fd1d](https://github.com/crevissepartners/projmux/commit/f97fd1d929f9a59e73efebbf26a47b72db33dfec))
* **usage:** record state lock timeouts in the operations journal ([#1363](https://github.com/crevissepartners/projmux/issues/1363)) ([98165d5](https://github.com/crevissepartners/projmux/commit/98165d5ab1d810d462ae3e2d237cceee7a13b107))


### Performance Improvements

* **agent:** skip hook pane marker writes whose value is already set ([#1350](https://github.com/crevissepartners/projmux/issues/1350)) ([f90ffe3](https://github.com/crevissepartners/projmux/commit/f90ffe328b16e152a1f53f15316eb60c91db0160))
* **create:** cut tmux round trips held under the registry lock ([#1196](https://github.com/crevissepartners/projmux/issues/1196)) ([9fa00d3](https://github.com/crevissepartners/projmux/commit/9fa00d3c1e3c76e13d7951d6ba13d16d7e220197))
* **create:** read each route proof in one tmux invocation and pane defaults before the lock ([9fa00d3](https://github.com/crevissepartners/projmux/commit/9fa00d3c1e3c76e13d7951d6ba13d16d7e220197))

## [0.16.0](https://github.com/crevissepartners/projmux/compare/v0.15.3...v0.16.0) (2026-09-22)


### ⚠ BREAKING CHANGES

* **tui:** the Closed Project startup setting and ~/.config/projmux/sidebar-startup-picker are removed. A saved `off` is not migrated: a registered closed Project shows the startup screen again, and its default row, Continue project, opens it the way `off` did.
* **codex:** the nine `projmux agent app-server upgrade qualify|plan|apply|resume|abort` and `projmux agent app-server handover plan|apply|resume|abort` routes are removed, with the `agent app-server` group and its `app-server.*` agent capability rows; invoking them now returns the ordinary unknown-subcommand error. `projmux doctor` no longer emits the `codex_generation_pool`, `codex_stored_qualification`, or `codex_payload_free_capability` sections, and the replacement table's `L3` row reports provider sessions only: its pool and qualification signals and the `generation-pool-*`, `qualification-missing`, and `generation-handover-required` reason tokens are replaced by `registry-unobserved` and `provider-sessions-uncontradicted`. The hidden `projmux internal codex-generation-launch` supervisor route, the generation-pool qualification workflow and script, and docs/codex-generation-pool.md and docs/codex-stored-qualification.md are removed.
* **session:** removed `create snapshot`, `get snapshots`, `delete snapshot`, `restore snapshot` (and the `restore` group), `prune snapshot`, and the hidden `session-state` route; removed the Global and Project Settings Snapshots pages (auto-save toggle and interval, per-Project auto-save override, save latest/named, preview, delete); removed the Session picker snapshot view and the `SessionPopup:OpenState` keybinding; removed `doctor --section session-state` and the `session_state_resume`/`session_state_prune` JSON fields. The `${XDG_STATE_HOME}/projmux/sessions` directory is no longer read or written.
* **antigravity:** Antigravity usage display, the Antigravity approval-required notification, and mid-turn busy detail are gone; doctor JSON no longer has `statusline_config_path`; `agent capabilities` reports Antigravity usage as unsupported.
* **session:** the status-tick autosave and quit's save-and-quit are gone; sessionstate-autosave settings and PROJMUX_SESSIONSTATE_AUTOSAVE are ignored. Continue project on a root that is not a registered Project now refuses and points to Recreate Project instead of restoring a snapshot.

### Features

* **agent:** accept a session-scoped route incarnation beside the full digest ([#1067](https://github.com/crevissepartners/projmux/issues/1067)) ([50205dd](https://github.com/crevissepartners/projmux/commit/50205dd6c96b2e53dfb09904dc8d9a1d8165a044))
* **agent:** answer an opted-in Agent's question from the command line ([#1108](https://github.com/crevissepartners/projmux/issues/1108)) ([14f67d6](https://github.com/crevissepartners/projmux/commit/14f67d62acf69b04e8153f5cc08eec8697fe9c4e))
* **agent:** attach a persona to a running Agent and resume it in the same session ([#1073](https://github.com/crevissepartners/projmux/issues/1073)) ([4889295](https://github.com/crevissepartners/projmux/commit/488929569730f05e9310edcd082969ee63b34507))
* **agent:** give an Agent a persona file at create time ([#1061](https://github.com/crevissepartners/projmux/issues/1061)) ([254e024](https://github.com/crevissepartners/projmux/commit/254e024b9771a3d25555af36a699553c2932e0ba))
* **agentmessage:** move reclaimed message records to an append-only history log ([#1041](https://github.com/crevissepartners/projmux/issues/1041)) ([07b59ea](https://github.com/crevissepartners/projmux/commit/07b59ea6de4bf410b777324004e7f21afaccbb2e))
* **agentmessage:** represent an operator origin that no Agent route can claim ([#1059](https://github.com/crevissepartners/projmux/issues/1059)) ([8934007](https://github.com/crevissepartners/projmux/commit/89340070eab7142ca455079de5ec4198761a288f))
* **agent:** record which Agent created an Agent as creator annotations ([#1057](https://github.com/crevissepartners/projmux/issues/1057)) ([4a11376](https://github.com/crevissepartners/projmux/commit/4a1137686a9707469b35872f83894095a9919ef6))
* **agent:** resume an Agent with the persona it was created with ([#1068](https://github.com/crevissepartners/projmux/issues/1068)) ([68201d3](https://github.com/crevissepartners/projmux/commit/68201d3c805d3240f505446225170fa6766211de))
* **agent:** start a Codex Agent with a persona ([#1115](https://github.com/crevissepartners/projmux/issues/1115)) ([afae23f](https://github.com/crevissepartners/projmux/commit/afae23f0acab167dceab4f010bebe4d8e787eefa))
* **antigravity:** drop statusLine support and keep only the official hooks ([#1028](https://github.com/crevissepartners/projmux/issues/1028)) ([66b6ccd](https://github.com/crevissepartners/projmux/commit/66b6ccd60768d1f32cbcae314b02f7533e6fd76d))
* **app:** carry a schema version on the coordination frame ([#1044](https://github.com/crevissepartners/projmux/issues/1044)) ([ff85bfe](https://github.com/crevissepartners/projmux/commit/ff85bfe0c439c51c72db80672a5acaaeb585d4ee))
* **cli:** add an explicit initial provider flag to create window ([#1042](https://github.com/crevissepartners/projmux/issues/1042)) ([47be7ae](https://github.com/crevissepartners/projmux/commit/47be7ae712200c291b094312206719e6575d340c))
* **cli:** change labels after creation with projmux label ([#1132](https://github.com/crevissepartners/projmux/issues/1132)) ([a80d1ba](https://github.com/crevissepartners/projmux/commit/a80d1bad9e7d51df0932afa4508669043ab8c1be))
* **codex:** remove the private generation pool and its upgrade and handover commands ([#1036](https://github.com/crevissepartners/projmux/issues/1036)) ([fa90dea](https://github.com/crevissepartners/projmux/commit/fa90deaa2e1d9bf8086491f7f18b9b4416d47d5b))
* **config:** name a CLI path for enabling providers and keep CLI output in en-US ([#1069](https://github.com/crevissepartners/projmux/issues/1069)) ([b5688e7](https://github.com/crevissepartners/projmux/commit/b5688e7d0e9f6b951d71910e7cace4309e98e77a))
* **config:** reclaim retired Codex generation files on config apply ([#1037](https://github.com/crevissepartners/projmux/issues/1037)) ([65fd4eb](https://github.com/crevissepartners/projmux/commit/65fd4ebb547a99d51041eaa9e19dfdd8e22fdc66))
* **config:** reclaim retired Project snapshot and autosave files on config apply ([#1034](https://github.com/crevissepartners/projmux/issues/1034)) ([2522cd5](https://github.com/crevissepartners/projmux/commit/2522cd5e77b52ea249256bbc8b06dcf773dee099))
* **create:** let a Window-create intent name a stopped Project for a resumed Agent ([#1091](https://github.com/crevissepartners/projmux/issues/1091)) ([d4e5e8b](https://github.com/crevissepartners/projmux/commit/d4e5e8b3f8651228554d15ae23eec17cf9451c51))
* **diagnostics:** record how long each create took and held the registry lock ([#1078](https://github.com/crevissepartners/projmux/issues/1078)) ([ee86896](https://github.com/crevissepartners/projmux/commit/ee8689628256599790b6c27c5d1c266c5719d2cf))
* **metadata:** name new Projects after their root directory ([#1058](https://github.com/crevissepartners/projmux/issues/1058)) ([d1096a5](https://github.com/crevissepartners/projmux/commit/d1096a5b536f632db5b8a44fe73f64c8b664b77a))
* **session:** remove Project snapshot commands, settings, and storage code ([#1030](https://github.com/crevissepartners/projmux/issues/1030)) ([3c3134e](https://github.com/crevissepartners/projmux/commit/3c3134eadcdc20dda8588327e5eec4bbe7cda38b))
* **session:** stop saving and reading Project snapshots outside explicit snapshot commands ([#1022](https://github.com/crevissepartners/projmux/issues/1022)) ([071596e](https://github.com/crevissepartners/projmux/commit/071596e12c032b128a239e1993c50c636119cbfc))
* **tui:** ask for the first Pane before a fresh Project open creates it ([#1055](https://github.com/crevissepartners/projmux/issues/1055)) ([9175223](https://github.com/crevissepartners/projmux/commit/917522362e3f5c6bf2e5a6cd452ebf3620e09a02))
* **tui:** ask for the new Window's first Pane before it is created ([#1053](https://github.com/crevissepartners/projmux/issues/1053)) ([5081a39](https://github.com/crevissepartners/projmux/commit/5081a3992fa9b0651fff1b5c639a4009a32951f7))
* **tui:** focus the new Pane after a UI split ([#1033](https://github.com/crevissepartners/projmux/issues/1033)) ([9c006f4](https://github.com/crevissepartners/projmux/commit/9c006f462cf879943f4311902943bff28533459b))
* **tui:** follow the saved launch default on Recreate and first open ([#1038](https://github.com/crevissepartners/projmux/issues/1038)) ([6485f1d](https://github.com/crevissepartners/projmux/commit/6485f1db28fb6fdab607c315ae49612d7dc29f51))
* **tui:** offer resume as a row in the launch picker ([#1054](https://github.com/crevissepartners/projmux/issues/1054)) ([8021656](https://github.com/crevissepartners/projmux/commit/8021656a73502cd0fa41c8f73a5d68e6bedeb892))
* **tui:** open new Windows with the saved launch default ([#1035](https://github.com/crevissepartners/projmux/issues/1035)) ([9b70d8b](https://github.com/crevissepartners/projmux/commit/9b70d8b7c2cf63ec3b04cb43ffa80b1e487bbe36))
* **tui:** rename the Recreate Project row and remove the closed-Project startup setting ([#1048](https://github.com/crevissepartners/projmux/issues/1048)) ([9a18ce6](https://github.com/crevissepartners/projmux/commit/9a18ce6b169092b75422f257102e083a5de5beaf))
* **web:** add the projmux web client ([#1023](https://github.com/crevissepartners/projmux/issues/1023)) ([ff311bf](https://github.com/crevissepartners/projmux/commit/ff311bf6832685956491cf03eef12b274bad8587))
* **web:** keep web settings in their own layer ([#1066](https://github.com/crevissepartners/projmux/issues/1066)) ([e608831](https://github.com/crevissepartners/projmux/commit/e608831e84a48bcc4be969f89f1b481d9aea89ef))
* **web:** ship the CLI and TUI only ([#1129](https://github.com/crevissepartners/projmux/issues/1129)) ([8ef2e20](https://github.com/crevissepartners/projmux/commit/8ef2e204fde9e67b1ab655b8b32ba6b3b7a9b507))
* **web:** show how Agents relate on a Project graph tab and Home ([#1065](https://github.com/crevissepartners/projmux/issues/1065)) ([98f096d](https://github.com/crevissepartners/projmux/commit/98f096d1fe06fed5f9e1791f63bf4ee46e7d629c))


### Bug Fixes

* **agent:** answer a message the previous Claude helper delivered ([#1072](https://github.com/crevissepartners/projmux/issues/1072)) ([a347362](https://github.com/crevissepartners/projmux/commit/a3473626c1ab61ff3210c6a598fe96d39bb70ca2))
* **agent:** choose start or steer from one lifecycle read ([#1109](https://github.com/crevissepartners/projmux/issues/1109)) ([8ae6e56](https://github.com/crevissepartners/projmux/commit/8ae6e563130feb81e5b7d682e3f463e3fce0f5e7))
* **agent:** create agents in stopped projects ([#1113](https://github.com/crevissepartners/projmux/issues/1113)) ([0ed288c](https://github.com/crevissepartners/projmux/commit/0ed288c35480a8424c47cb6f552e0053c31dbdc3))
* **agent:** deliver held messages once a denied permission ends the Claude turn ([#1105](https://github.com/crevissepartners/projmux/issues/1105)) ([dd5ed0b](https://github.com/crevissepartners/projmux/commit/dd5ed0b4f4c6c6ced5f84b7852129525c5aca260))
* **agent:** fall back to the legacy turn path for an older control epoch ([#1110](https://github.com/crevissepartners/projmux/issues/1110)) ([840832c](https://github.com/crevissepartners/projmux/commit/840832c0b059e37f32db5bb810ba022a652c1c63))
* **agent:** give Claude coordination probes a load-tolerant bound and an honest refusal reason ([#1052](https://github.com/crevissepartners/projmux/issues/1052)) ([bd8c108](https://github.com/crevissepartners/projmux/commit/bd8c108cdda5c9960c2d305c6fe13048829f5842))
* **agent:** give create agent activation confirmation a load-tolerant bound ([#1047](https://github.com/crevissepartners/projmux/issues/1047)) ([b75ab0a](https://github.com/crevissepartners/projmux/commit/b75ab0a5d901ea43c1ec287a42665348876b8865))
* **agent:** hold peer messages while a Claude Agent shows a question ([#1074](https://github.com/crevissepartners/projmux/issues/1074)) ([1709c64](https://github.com/crevissepartners/projmux/commit/1709c646c59f877634f2b62c6daff989dc526f7b))
* **agent:** keep releasing held messages when the target's helper is slow to answer ([#1088](https://github.com/crevissepartners/projmux/issues/1088)) ([7f5143e](https://github.com/crevissepartners/projmux/commit/7f5143e362123dd67b816d879daf4123fbeabe1c))
* **agent:** keep route incarnation stable while the provider session lives ([#1070](https://github.com/crevissepartners/projmux/issues/1070)) ([717e47e](https://github.com/crevissepartners/projmux/commit/717e47e26adb7f9cacc32f1b04e3cedc54587ecf))
* **agent:** keep the effort a Claude Agent was created with across resumes ([#1095](https://github.com/crevissepartners/projmux/issues/1095)) ([fc079d2](https://github.com/crevissepartners/projmux/commit/fc079d2194b7a9617825ecc51cad7a59c68781c3))
* **agent:** keep the new persona when attach's stop closed the Pane but failed ([#1096](https://github.com/crevissepartners/projmux/issues/1096)) ([db93794](https://github.com/crevissepartners/projmux/commit/db93794ba5d84ec8c4de03c93b8838a0ff95e88a))
* **agent:** keep the operator frame variant inside the unreleased frame v2 ([#1062](https://github.com/crevissepartners/projmux/issues/1062)) ([0089a93](https://github.com/crevissepartners/projmux/commit/0089a934b9e1babeef951a4bbb0a91e1e12197c3))
* **agentmessage:** accept a first explicit reply attempt when the store is full ([#1046](https://github.com/crevissepartners/projmux/issues/1046)) ([94481d5](https://github.com/crevissepartners/projmux/commit/94481d5761b2950783685b5de584ee7acd869af3))
* **agentmessage:** expire past-deadline records so they stop holding store slots ([#1050](https://github.com/crevissepartners/projmux/issues/1050)) ([f426d02](https://github.com/crevissepartners/projmux/commit/f426d0293f0b39eb7c46271914f6d7705282a071))
* **agent:** pick up messages held while a watched release window was closing ([#1124](https://github.com/crevissepartners/projmux/issues/1124)) ([6faf098](https://github.com/crevissepartners/projmux/commit/6faf09818a0c0629cfbb1683a463d73ea9885462))
* **agent:** project the pane badge when a watched release ends a blocked turn ([#1123](https://github.com/crevissepartners/projmux/issues/1123)) ([2fc9581](https://github.com/crevissepartners/projmux/commit/2fc95814cccfb0453532fa44d3b53087c92cd793))
* **agent:** resume a picked conversation with the launch values its Agent had ([#1099](https://github.com/crevissepartners/projmux/issues/1099)) ([fa1a561](https://github.com/crevissepartners/projmux/commit/fa1a56118f9b12af62d71e5004aca2c7d77d703b))
* **ai:** find Claude conversations under a root whose path has a dot ([#1103](https://github.com/crevissepartners/projmux/issues/1103)) ([1f21e58](https://github.com/crevissepartners/projmux/commit/1f21e5853c4f8c33e18bf67ec49649af967d5adf))
* **app:** let the broker wait briefly for the message store lock ([#1049](https://github.com/crevissepartners/projmux/issues/1049)) ([c022e03](https://github.com/crevissepartners/projmux/commit/c022e0375cc5a5194353835dafff696ddb3a6a2f))
* **app:** stop copying aiCommand locks into the config apply migration ([#1106](https://github.com/crevissepartners/projmux/issues/1106)) ([3c507e5](https://github.com/crevissepartners/projmux/commit/3c507e5076f18f267c92997721c770fbec43b361))
* **build:** stamp no revision on worktree builds instead of the enclosing checkout's ([#1077](https://github.com/crevissepartners/projmux/issues/1077)) ([3366e92](https://github.com/crevissepartners/projmux/commit/3366e929410b9e2f1952fbea320c0f7c85ad8f00))
* **claude:** name a recovery the current Agent phase can actually run ([#1116](https://github.com/crevissepartners/projmux/issues/1116)) ([6bcff10](https://github.com/crevissepartners/projmux/commit/6bcff10b788b125962d0f95382140d22ed5c3aea))
* **claude:** tell the three ways a registration can be missing ([#1114](https://github.com/crevissepartners/projmux/issues/1114)) ([82fd61d](https://github.com/crevissepartners/projmux/commit/82fd61d35966fb4ac14054805d28a8b87041691d))
* **codex:** give the daemon version probe its own load-tolerant timeout ([#1026](https://github.com/crevissepartners/projmux/issues/1026)) ([686e446](https://github.com/crevissepartners/projmux/commit/686e446f41ca7d570f6d23b6de3fe19a35093452))
* **codex:** give the readiness proxy probe a load-tolerant floor ([#1032](https://github.com/crevissepartners/projmux/issues/1032)) ([7618b0a](https://github.com/crevissepartners/projmux/commit/7618b0a6e50efbf2df34b44e62b93fb828a27f4b))
* **codex:** keep controlling a bound thread while an install drains ([#1122](https://github.com/crevissepartners/projmux/issues/1122)) ([815db86](https://github.com/crevissepartners/projmux/commit/815db86e9d6d59d6a4456b838b0cd612b080055b))
* **codex:** recognize the daemon version behind the projmux client user agent ([#1024](https://github.com/crevissepartners/projmux/issues/1024)) ([48e78d8](https://github.com/crevissepartners/projmux/commit/48e78d840f126d810414936bd72ad05c0ab5e4f5))
* **codex:** refuse endpoint skew instead of launching a private app-server generation ([#1020](https://github.com/crevissepartners/projmux/issues/1020)) ([010de47](https://github.com/crevissepartners/projmux/commit/010de478b13948f574774585490ca07f64db696f))
* **codex:** route retired generation references to the daemon endpoint ([#1029](https://github.com/crevissepartners/projmux/issues/1029)) ([9545a2f](https://github.com/crevissepartners/projmux/commit/9545a2f04f72b398c4f77a2140f0b3094fce55fb))
* **codex:** say when a turn write was refused by an install drain ([#1121](https://github.com/crevissepartners/projmux/issues/1121)) ([95e7a1c](https://github.com/crevissepartners/projmux/commit/95e7a1ccc1508636342401f877effed625c95581))
* **config:** declare each setting's layer and keep public CLI routes off front layers ([#1071](https://github.com/crevissepartners/projmux/issues/1071)) ([88739fb](https://github.com/crevissepartners/projmux/commit/88739fbec05f81ce6aa44d8985ef430eed7abc14))
* **config:** read web.toml past keys this build does not know and keep them on write ([#1075](https://github.com/crevissepartners/projmux/issues/1075)) ([aeb99ae](https://github.com/crevissepartners/projmux/commit/aeb99aee431ecead46f5aa23fe1a56835b082a9e))
* **controller:** lower the live flag when a session ends on the hook's server ([#1102](https://github.com/crevissepartners/projmux/issues/1102)) ([b9367c6](https://github.com/crevissepartners/projmux/commit/b9367c62756ed1341ce917a59d1d85bc6cc97a78))
* **delete:** accept a paneless Failed Agent as an exact Registry-only delete target ([#1087](https://github.com/crevissepartners/projmux/issues/1087)) ([4aa9d3e](https://github.com/crevissepartners/projmux/commit/4aa9d3eca0a8503a0b61c089f2053ad80b34925d))
* **focus:** resolve uid: selectors through the Registry ([#1128](https://github.com/crevissepartners/projmux/issues/1128)) ([53f8c25](https://github.com/crevissepartners/projmux/commit/53f8c25408143f01691a5507aa07d9902943efca))
* **install:** deliver drain requests to live Codex brokers ([#1112](https://github.com/crevissepartners/projmux/issues/1112)) ([29063ee](https://github.com/crevissepartners/projmux/commit/29063eeea42ea79b412a94beb7cde67cb326f9aa))
* **install:** surface broker replacement failures ([#1111](https://github.com/crevissepartners/projmux/issues/1111)) ([a08bd26](https://github.com/crevissepartners/projmux/commit/a08bd261430f47c90483729d398286df3ed21673))
* **lifecycle:** find the app server when start or stop project runs outside tmux ([#1085](https://github.com/crevissepartners/projmux/issues/1085)) ([9d009b5](https://github.com/crevissepartners/projmux/commit/9d009b564388c88138528f8caadab28d6ee13cb5))
* **lifecycle:** record the Project session as not live after stop project ([#1086](https://github.com/crevissepartners/projmux/issues/1086)) ([ec2f9a7](https://github.com/crevissepartners/projmux/commit/ec2f9a77dcdec0fb746d3da199e0f9884e7d30b1))
* **materialize:** reobserve a session kill without the -a flag ([#1040](https://github.com/crevissepartners/projmux/issues/1040)) ([7cea8d5](https://github.com/crevissepartners/projmux/commit/7cea8d5e11db3dd2f1dc0963c4c09a08ed5c5523))
* **message:** say which envelope rule a refusal broke ([#1117](https://github.com/crevissepartners/projmux/issues/1117)) ([6fb72a7](https://github.com/crevissepartners/projmux/commit/6fb72a72c454087e61bce82600155c72e6ee2d6b))
* **reconcile:** keep the live flag of Projects recorded on another app server ([#1104](https://github.com/crevissepartners/projmux/issues/1104)) ([849c249](https://github.com/crevissepartners/projmux/commit/849c24902c034dce4f0675555dfccbc42092983e))
* **reconcile:** lower the live flag of a Project whose session ended on the reconciled server ([#1100](https://github.com/crevissepartners/projmux/issues/1100)) ([14dfdb2](https://github.com/crevissepartners/projmux/commit/14dfdb21fcc1e5368bc858cabf1f7f7fbc95f21f))
* **reconcile:** lower the live flag of Projects recorded on a server that is no longer running ([#1101](https://github.com/crevissepartners/projmux/issues/1101)) ([dd9df51](https://github.com/crevissepartners/projmux/commit/dd9df5113a16416fa2ba89a97909cccca1dea1e3))
* **runtime:** name a missing anchor pane and drop the resume anchor requirement ([#1131](https://github.com/crevissepartners/projmux/issues/1131)) ([b338a9d](https://github.com/crevissepartners/projmux/commit/b338a9dcad8b54836033c234fc723db73e660374))
* **tmux:** close the split picker popup when a target is chosen ([#1051](https://github.com/crevissepartners/projmux/issues/1051)) ([b3814ee](https://github.com/crevissepartners/projmux/commit/b3814ee7afc7395da7906fae91380a3bb98c926d))
* **tmux:** keep a committed create successful when its result line cannot be shown ([#1045](https://github.com/crevissepartners/projmux/issues/1045)) ([b001868](https://github.com/crevissepartners/projmux/commit/b0018685c20d74beaa0972e9947cbbe4fa7efff3))
* **tui:** fit every client failure line to the pressing client ([#1119](https://github.com/crevissepartners/projmux/issues/1119)) ([183b43a](https://github.com/crevissepartners/projmux/commit/183b43ac601ba7de1e2ed0e5b67e42691ee117b1))
* **tui:** fit the three success and notice lines to the pressing client ([#1120](https://github.com/crevissepartners/projmux/issues/1120)) ([9a09517](https://github.com/crevissepartners/projmux/commit/9a09517c4c2f1f59d24a00090fb0005c4052f3be))
* **tui:** lead a failed new Window line with its outcome and fit it to the client ([#1094](https://github.com/crevissepartners/projmux/issues/1094)) ([7ce74f5](https://github.com/crevissepartners/projmux/commit/7ce74f5cecba4670e175c92621bbd382ba107a3e))
* **tui:** show the closed-Project startup screen only for registered Projects ([#1043](https://github.com/crevissepartners/projmux/issues/1043)) ([7eac9f6](https://github.com/crevissepartners/projmux/commit/7eac9f67be20b79b5043a28d9b7346cea0a9ebe0))
* **tui:** show the create warnings a new Window already writes ([#1118](https://github.com/crevissepartners/projmux/issues/1118)) ([d676fde](https://github.com/crevissepartners/projmux/commit/d676fdeff745f8771908c75112682048790cfbe3))


### Performance Improvements

* **agent:** carry only what readers use in the coordination frame ([#1056](https://github.com/crevissepartners/projmux/issues/1056)) ([172005e](https://github.com/crevissepartners/projmux/commit/172005ef76a438896fe8444e7a05cbd53531de79))
* **agentmessage:** write only the fields readers use in the reclaim log ([#1063](https://github.com/crevissepartners/projmux/issues/1063)) ([226da05](https://github.com/crevissepartners/projmux/commit/226da052fa59984f8218d572c1a234c2e2f10f61))
* **app:** stop re-proving tmux server identity between writes in one create ([#1060](https://github.com/crevissepartners/projmux/issues/1060)) ([9616066](https://github.com/crevissepartners/projmux/commit/96160668552c6521fab121ed28ea47b25fb035e3))
* **tui:** open a new Window with its Agent in one create ([#1064](https://github.com/crevissepartners/projmux/issues/1064)) ([17c67a0](https://github.com/crevissepartners/projmux/commit/17c67a00aca6e671a5ee4adfcc4513f745af8b2e))
* **tui:** open the launch picker without repeating work before its first frame ([#1097](https://github.com/crevissepartners/projmux/issues/1097)) ([81cb806](https://github.com/crevissepartners/projmux/commit/81cb8063ad382f5f82b3f6e14513070ae8f24363))

## [0.15.3](https://github.com/crevissepartners/projmux/compare/v0.15.2...v0.15.3) (2026-09-16)


### Features

* **cli:** add prune agent for stale Offline and Failed Agents ([#1002](https://github.com/crevissepartners/projmux/issues/1002)) ([c8ab919](https://github.com/crevissepartners/projmux/commit/c8ab91986a750a1aa6cc1130c9aa4306fdfe3ffc))
* **create:** start splits in the active Pane directory on request ([#1007](https://github.com/crevissepartners/projmux/issues/1007)) ([3639b77](https://github.com/crevissepartners/projmux/commit/3639b77093e26fd594a5d50ca411393f0d5bffe0))
* **settings:** choose where UI splits start ([#1010](https://github.com/crevissepartners/projmux/issues/1010)) ([abcf26f](https://github.com/crevissepartners/projmux/commit/abcf26f7795212823c56b1cda5b33c841b3e4443))
* **settings:** search every setting from the Settings root ([#1011](https://github.com/crevissepartners/projmux/issues/1011)) ([da7e371](https://github.com/crevissepartners/projmux/commit/da7e37168895ab77fceba9e8326e0c9e2baae00a))
* **usage:** color the Codex fallback label instead of tagging it ([#1016](https://github.com/crevissepartners/projmux/issues/1016)) ([502eae7](https://github.com/crevissepartners/projmux/commit/502eae71274b300d2fc5d900935a7648cd93f1a4))
* **window:** move the pressing client to a Window created from the window-create intent ([#1004](https://github.com/crevissepartners/projmux/issues/1004)) ([b61b38b](https://github.com/crevissepartners/projmux/commit/b61b38b12b915bcd367882ebe3a81b1f5a5208ee))


### Bug Fixes

* **agent-message:** exit nonzero when a sent message ends undelivered ([#1001](https://github.com/crevissepartners/projmux/issues/1001)) ([4f0df7b](https://github.com/crevissepartners/projmux/commit/4f0df7ba362974e1c60a3eac18ad19bd8bfb22f3))
* **agent-message:** judge Claude push content by the frame budget with a sized refusal ([#996](https://github.com/crevissepartners/projmux/issues/996)) ([2d3fe1a](https://github.com/crevissepartners/projmux/commit/2d3fe1a8471e4b03b7ce09b762d8679723b93020))
* **agent-message:** refuse bodies whose rendered push frame exceeds the budget at send ([#1000](https://github.com/crevissepartners/projmux/issues/1000)) ([7be21da](https://github.com/crevissepartners/projmux/commit/7be21da13a5ff936c1c22b0c911c4debffec7c83))
* **continue:** carry resumed Agent Pane names across Continue and resume ([#1003](https://github.com/crevissepartners/projmux/issues/1003)) ([5e97d75](https://github.com/crevissepartners/projmux/commit/5e97d75aefea5448378aa83196dbc90eae21aa11))
* **e2e:** pin the local admission root to the caller EUID ([#981](https://github.com/crevissepartners/projmux/issues/981)) ([7733024](https://github.com/crevissepartners/projmux/commit/773302437d0beb0058e6e7c9d344710c597fceea))
* **keybindings:** persist Window and Pane renames through the registry ([#994](https://github.com/crevissepartners/projmux/issues/994)) ([1e7888c](https://github.com/crevissepartners/projmux/commit/1e7888ca3c178d0a3589b53eaa1912f546da1287))
* **materialize:** accept Window names that look like tmux flags ([#997](https://github.com/crevissepartners/projmux/issues/997)) ([b94d71d](https://github.com/crevissepartners/projmux/commit/b94d71d80b8e528fd46f0bd0e789b845320d2c21))
* **materialize:** name the first Window from the registry on create and Continue ([#993](https://github.com/crevissepartners/projmux/issues/993)) ([341dad5](https://github.com/crevissepartners/projmux/commit/341dad501c18b3598374b7cdf61ce5a6ef0f79e4))
* **metadata:** resolve the window anchor eligibility predicate in one owner ([#985](https://github.com/crevissepartners/projmux/issues/985)) ([a5002ab](https://github.com/crevissepartners/projmux/commit/a5002ab3a699c77095bf06cc3e92cb544ae5a5ad))
* **notify:** focus and ack stale notification rows whose pane still exists ([#1017](https://github.com/crevissepartners/projmux/issues/1017)) ([b8e0ce8](https://github.com/crevissepartners/projmux/commit/b8e0ce8789091995dd0ed45a667c947b52589fad))
* **rename:** converge the CLI window rename onto the tmux window name ([#1008](https://github.com/crevissepartners/projmux/issues/1008)) ([232baf3](https://github.com/crevissepartners/projmux/commit/232baf3f96b873090df11ee344b87e42cc274089))
* **settings:** keep typed option names aimed at their own row ([#1015](https://github.com/crevissepartners/projmux/issues/1015)) ([d83e208](https://github.com/crevissepartners/projmux/commit/d83e208bf2881b6c2e9d9fa9941617038b606b12))
* **settings:** match rendered locale labels when searching settings rows ([#1005](https://github.com/crevissepartners/projmux/issues/1005)) ([b21a481](https://github.com/crevissepartners/projmux/commit/b21a48106619573d4b217faab6050e94179b878b))
* **tmux:** end rename-window options before the Window name ([#999](https://github.com/crevissepartners/projmux/issues/999)) ([c9ef054](https://github.com/crevissepartners/projmux/commit/c9ef054d998d2ce4063d692c8c97eedd5a7cb4e0))
* **usage:** collect due adapters on status ticks that apply a native event batch ([#1009](https://github.com/crevissepartners/projmux/issues/1009)) ([b29cc53](https://github.com/crevissepartners/projmux/commit/b29cc538ecd6c2891e87131a38a6c2fb608b0101))
* **usage:** record why Claude usage collection failed in the operations journal ([#1014](https://github.com/crevissepartners/projmux/issues/1014)) ([103881d](https://github.com/crevissepartners/projmux/commit/103881d9138a125df61a21964a78c8fdac7c2795))


### Performance Improvements

* **app:** reuse route guard identity proofs within one Continue replay ([#1018](https://github.com/crevissepartners/projmux/issues/1018)) ([e35651e](https://github.com/crevissepartners/projmux/commit/e35651e157222acad6d69f8d75f4628894ed5cf4))
* **app:** reuse route guard identity proofs within one create transaction ([#1012](https://github.com/crevissepartners/projmux/issues/1012)) ([82df4a7](https://github.com/crevissepartners/projmux/commit/82df4a79c5d232ce2a91a532ad17e8a5f08b45eb))
* **claude:** reload the registry on the idle helper tick only when it changed ([#991](https://github.com/crevissepartners/projmux/issues/991)) ([60f15a1](https://github.com/crevissepartners/projmux/commit/60f15a15eaaca52c30eef5341721b094f52a9197))
* **hooks:** mark the pane once per quiet Antigravity hook event ([#992](https://github.com/crevissepartners/projmux/issues/992)) ([1e23f2e](https://github.com/crevissepartners/projmux/commit/1e23f2e9d7d3b8789ecc92c454e372d416036a6f))
* **hooks:** mark the pane once per quiet Claude hook event ([#990](https://github.com/crevissepartners/projmux/issues/990)) ([6d9a85a](https://github.com/crevissepartners/projmux/commit/6d9a85a290ce09b3e00114ff3fa09bf0a735eaea))
* **metadata:** classify the registry schema without a second full decode ([#998](https://github.com/crevissepartners/projmux/issues/998)) ([d589882](https://github.com/crevissepartners/projmux/commit/d589882c0b97537b0b4fa6c6a8299cf93e130c1d))

## [0.15.2](https://github.com/crevissepartners/projmux/compare/v0.15.1...v0.15.2) (2026-09-13)


### Features

* **keybindings:** route managed prefix x and & through canonical delete ([#975](https://github.com/crevissepartners/projmux/issues/975)) ([64dbc67](https://github.com/crevissepartners/projmux/commit/64dbc67a7ef966db73fb39aefed65a7064f8696a))
* **keybindings:** route managed tmux menu Kill through canonical delete ([#977](https://github.com/crevissepartners/projmux/issues/977)) ([a205264](https://github.com/crevissepartners/projmux/commit/a2052641cda87fbc73fe1c10cdec7f42ba545c21))


### Bug Fixes

* **topology:** record replayed Window bindings so a clean exit deletes them ([#978](https://github.com/crevissepartners/projmux/issues/978)) ([e1eea19](https://github.com/crevissepartners/projmux/commit/e1eea19918fb770619fdfd2126ecff2818971e5f))

## [0.15.1](https://github.com/crevissepartners/projmux/compare/v0.15.0...v0.15.1) (2026-09-13)


### Features

* **agent:** resume retained conversations after unplanned stops ([#964](https://github.com/crevissepartners/projmux/issues/964)) ([6ef9e72](https://github.com/crevissepartners/projmux/commit/6ef9e72258fb558b21d6a3ecb7d9581fe0f7aa01))
* **cli:** show age in default resource lists ([#959](https://github.com/crevissepartners/projmux/issues/959)) ([2f1de99](https://github.com/crevissepartners/projmux/commit/2f1de992b0036120582ad9a810a04d27b5d23ca7))
* **diagnostics:** journal Window teardown decisions ([#974](https://github.com/crevissepartners/projmux/issues/974)) ([b249d55](https://github.com/crevissepartners/projmux/commit/b249d5507d49891525de7a843366f42eb7103de8))
* **diagnostics:** report Continue recovery outcomes ([#966](https://github.com/crevissepartners/projmux/issues/966)) ([af759da](https://github.com/crevissepartners/projmux/commit/af759daa0d0177a996951a5e94a435d47403c59f))
* **doctor:** identify Codex endpoint generation mismatch risks ([#955](https://github.com/crevissepartners/projmux/issues/955)) ([4d3da1b](https://github.com/crevissepartners/projmux/commit/4d3da1b1c862e04bd0d232c84fb279185897dad8))
* **doctor:** report stored Codex version-pair qualification ([#954](https://github.com/crevissepartners/projmux/issues/954)) ([b2c68c6](https://github.com/crevissepartners/projmux/commit/b2c68c6eba908d4bc9b0078d02c9f3a55a636aaa))


### Bug Fixes

* **agent:** expose source anchors and label unverified claims ([#956](https://github.com/crevissepartners/projmux/issues/956)) ([2bc0337](https://github.com/crevissepartners/projmux/commit/2bc0337159302a0c7a271056681bc2cdb20fc586))
* **agent:** preserve failed reply causes and safe retry paths ([#960](https://github.com/crevissepartners/projmux/issues/960)) ([95ecd01](https://github.com/crevissepartners/projmux/commit/95ecd01537aaf2bacdf50e29a6f5989400a9d10e))
* **agent:** preserve provider frame rejection reasons ([#957](https://github.com/crevissepartners/projmux/issues/957)) ([c780a16](https://github.com/crevissepartners/projmux/commit/c780a16c43f1c734a4ea6d7bbe91a1d780ab1cee))
* **agent:** report Codex coordination push failures to senders ([#962](https://github.com/crevissepartners/projmux/issues/962)) ([18b0e9f](https://github.com/crevissepartners/projmux/commit/18b0e9f6282e5cd46bc511053338e103d4d62b6b))
* **codex:** make unmanaged endpoint recovery guidance actionable ([#961](https://github.com/crevissepartners/projmux/issues/961)) ([d0bd5d9](https://github.com/crevissepartners/projmux/commit/d0bd5d94171111e47b117976bb3eb52f44069259))
* **codex:** preserve recovery diagnostics and manager ownership evidence ([#969](https://github.com/crevissepartners/projmux/issues/969)) ([bf150b8](https://github.com/crevissepartners/projmux/commit/bf150b81aa3a8f9dc21ed1418c2fda9b05f607aa))
* **codex:** rebind recovered clients to verified authority ([#967](https://github.com/crevissepartners/projmux/issues/967)) ([c610a77](https://github.com/crevissepartners/projmux/commit/c610a77c61658615145cf11e8eda47895ab88ec6))
* **registry:** keep every anchor writer inside the validator's anchor predicate ([#971](https://github.com/crevissepartners/projmux/issues/971)) ([dc0f91e](https://github.com/crevissepartners/projmux/commit/dc0f91e6201e760a0306d0b2b7b5e1ad88c3ed55))
* **replacement:** point report-only routes and delete refusals at runnable commands ([#972](https://github.com/crevissepartners/projmux/issues/972)) ([c55119c](https://github.com/crevissepartners/projmux/commit/c55119c8e6922769e588a96dc44c59d7638364e9))
* **snapshot:** skip unbound Panes in the runtime id duplicate check ([#970](https://github.com/crevissepartners/projmux/issues/970)) ([3e56c2b](https://github.com/crevissepartners/projmux/commit/3e56c2b2096c0e5a5ad2c71a5ca25e8c0063d445))
* **snapshot:** skip unbound Windows in the runtime id duplicate check ([#973](https://github.com/crevissepartners/projmux/issues/973)) ([2d2c623](https://github.com/crevissepartners/projmux/commit/2d2c623e596a10c691ee1078bdb36d0b9c926b84))
* **usage:** recover quiet Codex rate-limit connections ([#965](https://github.com/crevissepartners/projmux/issues/965)) ([077c46a](https://github.com/crevissepartners/projmux/commit/077c46a600d4d473ac38b6832875054e2d397387))

## [0.15.0](https://github.com/crevissepartners/projmux/compare/v0.14.2...v0.15.0) (2026-09-09)


### ⚠ BREAKING CHANGES

* **release:** declare the agent message wait removal as breaking

### Features

* **agent:** add Claude coordination ingress ([#936](https://github.com/crevissepartners/projmux/issues/936)) ([c6c784f](https://github.com/crevissepartners/projmux/commit/c6c784f255a7487aab298b3f1ed951e300e032d5))
* **agent:** add provider-neutral message broker ([#944](https://github.com/crevissepartners/projmux/issues/944)) ([bb39f4b](https://github.com/crevissepartners/projmux/commit/bb39f4babc00d43929b3720b59f8fff672f61f6a))
* **agent:** bind Claude coordination endpoints ([#904](https://github.com/crevissepartners/projmux/issues/904)) ([ae26db3](https://github.com/crevissepartners/projmux/commit/ae26db34d9c708595653bee551b6ae75f1caac69))
* **agent:** deliver peer messages by push in both directions ([#947](https://github.com/crevissepartners/projmux/issues/947)) ([524f6f8](https://github.com/crevissepartners/projmux/commit/524f6f82bf964287d4c553c737dad4b822d5c4cf))
* **agent:** expose provider capability matrix ([#899](https://github.com/crevissepartners/projmux/issues/899)) ([62506da](https://github.com/crevissepartners/projmux/commit/62506dad8bfd613cb8a4d7fcb4c45d934101b2c4))
* **cli:** declare seven-axis command effects ([#884](https://github.com/crevissepartners/projmux/issues/884)) ([e95141b](https://github.com/crevissepartners/projmux/commit/e95141ba1be4360feb7bbe54e937672f80509c72))
* **cli:** default project-only child create to the primary window ([#896](https://github.com/crevissepartners/projmux/issues/896)) ([8f1f472](https://github.com/crevissepartners/projmux/commit/8f1f47267ec4ff8ee331bed5fd673657e0c2ad6b))
* **cli:** make child create cardinality explicit ([#893](https://github.com/crevissepartners/projmux/issues/893)) ([34bccfd](https://github.com/crevissepartners/projmux/commit/34bccfd5785dabc61d7d21c7c37dcba4d71a1e9d))
* **cli:** make project lifecycle verbs and receipts honest ([#890](https://github.com/crevissepartners/projmux/issues/890)) ([0bbc209](https://github.com/crevissepartners/projmux/commit/0bbc2099b9c3c3c46dfdb409a55902016f6ae6e6))
* **codex:** add broker generation pool and private host ([#871](https://github.com/crevissepartners/projmux/issues/871)) ([9d4bddd](https://github.com/crevissepartners/projmux/commit/9d4bddd4821daf0c2199489b9078446b070a7607))
* **codex:** add generation-aware lifecycle projection ([#870](https://github.com/crevissepartners/projmux/issues/870)) ([b888a07](https://github.com/crevissepartners/projmux/commit/b888a07dee10291700ff8c127bc4c11e5a63f824))
* **codex:** add journaled generation handover ([#876](https://github.com/crevissepartners/projmux/issues/876)) ([19b667f](https://github.com/crevissepartners/projmux/commit/19b667fc41765eb76f15221a100368d52edb9a4b))
* **codex:** add rolling generation admission and drain ([#874](https://github.com/crevissepartners/projmux/issues/874)) ([bc64319](https://github.com/crevissepartners/projmux/commit/bc6431961d013c35a4b0aeda1dfa4fdba5280291))
* **codex:** complete generation continuity surfaces ([#877](https://github.com/crevissepartners/projmux/issues/877)) ([2d7f553](https://github.com/crevissepartners/projmux/commit/2d7f553c9d7654621a2c7abc0832dbe322bd69b5))
* **codex:** emit a version-pair qualification receipt for any declared pair ([#929](https://github.com/crevissepartners/projmux/issues/929)) ([24dc3a8](https://github.com/crevissepartners/projmux/commit/24dc3a862e97b950289bb3884c688b98e62ca5f0))
* **codex:** gate managed generation activation on version-pair qualification ([#952](https://github.com/crevissepartners/projmux/issues/952)) ([07b94d1](https://github.com/crevissepartners/projmux/commit/07b94d18eef24a5a9994298225c836eb5f3015ff))
* **codex:** model app-server generations and qualification ([#869](https://github.com/crevissepartners/projmux/issues/869)) ([37aa747](https://github.com/crevissepartners/projmux/commit/37aa7478a7803bc7c593904500002f73a3899e74))
* **codex:** qualify exact payload-free capabilities ([#883](https://github.com/crevissepartners/projmux/issues/883)) ([a171609](https://github.com/crevissepartners/projmux/commit/a1716091a5972e7fa85753e343ea7d27810dc9a1))
* **codex:** record why the app-server observer loses its epoch ([#903](https://github.com/crevissepartners/projmux/issues/903)) ([046568f](https://github.com/crevissepartners/projmux/commit/046568f84a5627336d52e9a18cf6387e80b1743d))
* **codex:** route native agents by generation ([#872](https://github.com/crevissepartners/projmux/issues/872)) ([32a90f7](https://github.com/crevissepartners/projmux/commit/32a90f7392eb73e9cdb1fb7ed88d02513dac19b6))
* **create:** make child create target cardinality explicit ([34bccfd](https://github.com/crevissepartners/projmux/commit/34bccfd5785dabc61d7d21c7c37dcba4d71a1e9d))
* **create:** name agent-owned panes after their agent ([#898](https://github.com/crevissepartners/projmux/issues/898)) ([c5c37bb](https://github.com/crevissepartners/projmux/commit/c5c37bba6090fb0b0bbce8b56a4b03f0f9b389b9))
* **doctor:** name long-lived process roles behind the other bucket ([#949](https://github.com/crevissepartners/projmux/issues/949)) ([d14a0b3](https://github.com/crevissepartners/projmux/commit/d14a0b33d54ba0fdc39ce95aba54d60e852e48e6))
* **doctor:** report replacement and restore state across three layers ([#948](https://github.com/crevissepartners/projmux/issues/948)) ([a6b4536](https://github.com/crevissepartners/projmux/commit/a6b45364b5b249cbb769baac7e5b62008d53ba85))
* **doctor:** report replacement completion and restorability ([a6b4536](https://github.com/crevissepartners/projmux/commit/a6b45364b5b249cbb769baac7e5b62008d53ba85))
* **hooks:** give provider hooks their own pane identity ([#905](https://github.com/crevissepartners/projmux/issues/905)) ([1c08e5a](https://github.com/crevissepartners/projmux/commit/1c08e5acabac0a2f65350abc04461deb6fe14a1e))
* **install:** replace long-lived processes on image vintage mismatch ([#950](https://github.com/crevissepartners/projmux/issues/950)) ([f5a8dd7](https://github.com/crevissepartners/projmux/commit/f5a8dd75b8e41bd53bb4b2b34040f9b96d936845))
* **install:** report the long-lived processes an install left behind ([#932](https://github.com/crevissepartners/projmux/issues/932)) ([4e738ae](https://github.com/crevissepartners/projmux/commit/4e738ae7b98e7317a65465481e201bfd3a44aa62))
* **metadata:** migrate registry naming to schema v4 ([#886](https://github.com/crevissepartners/projmux/issues/886)) ([4618225](https://github.com/crevissepartners/projmux/commit/4618225112a4a0fb2421707920dcdecf8ae5fd87))
* **output:** include context in resource JSON ([#897](https://github.com/crevissepartners/projmux/issues/897)) ([9ea7610](https://github.com/crevissepartners/projmux/commit/9ea76102bdcd63c1a5ea603a462e30a94db66019))
* **picker:** show projmux bindings in resume picker ([#902](https://github.com/crevissepartners/projmux/issues/902)) ([f93ee08](https://github.com/crevissepartners/projmux/commit/f93ee08bb366f91b66e1c5eae7d24c0fc07ea1a9))
* **picker:** show provider session titles in resume picker ([#908](https://github.com/crevissepartners/projmux/issues/908)) ([63fcd87](https://github.com/crevissepartners/projmux/commit/63fcd8750e1553088c435491a1707ec1af4f9a2c))
* **settings:** add release channel opt-in to About Updates ([#911](https://github.com/crevissepartners/projmux/issues/911)) ([4ca2fee](https://github.com/crevissepartners/projmux/commit/4ca2fee9a2593b409cd9d7855183250cfc8cb55e))
* **update:** add opt-in release channel axis ([#909](https://github.com/crevissepartners/projmux/issues/909)) ([9488380](https://github.com/crevissepartners/projmux/commit/94883801f20167ab05ab1a5759ea707485721c68))
* **update:** apply the release channel the judgment used ([#910](https://github.com/crevissepartners/projmux/issues/910)) ([e02bf19](https://github.com/crevissepartners/projmux/commit/e02bf192b378042dde90880f35ab29e1367cb1bd))
* **view:** add compact and wide column profiles ([e13d390](https://github.com/crevissepartners/projmux/commit/e13d390e1a6a07330de838edad9cdc9fc08da4f6))
* **view:** add picker-local compact and wide control ([16b28aa](https://github.com/crevissepartners/projmux/commit/16b28aada4c402b583cba08df79500c7b1a59173))
* **view:** omit redundant kind from compact resource lists ([6edc7c7](https://github.com/crevissepartners/projmux/commit/6edc7c70a70a6bff2254d9b5708804208f82724e))


### Bug Fixes

* **agent:** make steer acceptance explicit ([#942](https://github.com/crevissepartners/projmux/issues/942)) ([b75ae8b](https://github.com/crevissepartners/projmux/commit/b75ae8be597d1703c2c16d499cc32371a27a0c2e))
* **agent:** read a settled codex authority before admitting a turn ([#914](https://github.com/crevissepartners/projmux/issues/914)) ([8a1b6bf](https://github.com/crevissepartners/projmux/commit/8a1b6bf723f344546a3d92b74735664f0df9febd))
* **agent:** reconcile stale turn state before start ([#939](https://github.com/crevissepartners/projmux/issues/939)) ([e09af5b](https://github.com/crevissepartners/projmux/commit/e09af5bc251bd6b311810c34196edd9f6610c784))
* **broker:** synchronize host startup and shutdown ([333cd3f](https://github.com/crevissepartners/projmux/commit/333cd3f9694a464c428932b73a42038a097c4d5b))
* **codex:** account for retained lifecycle projector state ([#938](https://github.com/crevissepartners/projmux/issues/938)) ([6bc5431](https://github.com/crevissepartners/projmux/commit/6bc543197a041924a246e872e92d505b053bd3f1))
* **codex:** activate managed generation after CLI upgrade ([#878](https://github.com/crevissepartners/projmux/issues/878)) ([1c0215c](https://github.com/crevissepartners/projmux/commit/1c0215c29ae1801e1820f306e13e588a8ac37c95))
* **codex:** bound lifecycle snapshots before broker IPC ([#935](https://github.com/crevissepartners/projmux/issues/935)) ([61f0a77](https://github.com/crevissepartners/projmux/commit/61f0a77bf81e5199c02da46c40b6141ea8ef52be))
* **codex:** fence reconnect-gap hook projection ([#867](https://github.com/crevissepartners/projmux/issues/867)) ([a86c2ee](https://github.com/crevissepartners/projmux/commit/a86c2ee73093072e1ca14736c7aa99f8deac2ea4))
* **codex:** gate empty threads on durable resume ([#879](https://github.com/crevissepartners/projmux/issues/879)) ([b4c2670](https://github.com/crevissepartners/projmux/commit/b4c2670023943f9bb57ccf5b20836aafc52b122a))
* **codex:** isolate resume route budget from the provider envelope ([#888](https://github.com/crevissepartners/projmux/issues/888)) ([462211a](https://github.com/crevissepartners/projmux/commit/462211a8e919333210c680befc0467d0f453b083))
* **codex:** keep the app-server control plane from cycling ([#915](https://github.com/crevissepartners/projmux/issues/915)) ([bd30013](https://github.com/crevissepartners/projmux/commit/bd3001310e26ad8417bb63f0fb13a1fa29138529))
* **codex:** keep the lifecycle observer recoverable when the last binding leaves ([#933](https://github.com/crevissepartners/projmux/issues/933)) ([3f007e8](https://github.com/crevissepartners/projmux/commit/3f007e82c81d7a783af5ff3fc6098db465424e22))
* **codex:** let a generation with no live obligation retire ([#931](https://github.com/crevissepartners/projmux/issues/931)) ([afc94f3](https://github.com/crevissepartners/projmux/commit/afc94f3f7ffbb38c565e04ab7938de8315407051))
* **codex:** make rolling smoke cleanup assertion-safe ([#875](https://github.com/crevissepartners/projmux/issues/875)) ([8324a77](https://github.com/crevissepartners/projmux/commit/8324a776155ebfbd91854cc430373eeffc0c0f95))
* **codex:** prove bounded lifecycle projection reserve ([#943](https://github.com/crevissepartners/projmux/issues/943)) ([993fa7c](https://github.com/crevissepartners/projmux/commit/993fa7c6417cf1eee8aa852af3abf089b7841ae5))
* **codex:** recover the lifecycle observer after a backlog overflow ([#930](https://github.com/crevissepartners/projmux/issues/930)) ([6598108](https://github.com/crevissepartners/projmux/commit/6598108d5f09263d01bb4cedd8ea4a96d2ae1686))
* **codex:** request state-db-only resume catalog listing ([#887](https://github.com/crevissepartners/projmux/issues/887)) ([a05524b](https://github.com/crevissepartners/projmux/commit/a05524bf395bd029cd3685a79379218d62e40a96))
* **codex:** restore payload-free interactive create ([8795097](https://github.com/crevissepartners/projmux/commit/8795097162cb7b17dc2bde57cd007836aa35ebbc))
* **codex:** retain bounded rollout rows when native is slow ([#889](https://github.com/crevissepartners/projmux/issues/889)) ([41e2a2a](https://github.com/crevissepartners/projmux/commit/41e2a2ac3ef5316735258a9b7353c6043ea67963))
* **codex:** settle resume provider status and elapsed independently ([#894](https://github.com/crevissepartners/projmux/issues/894)) ([c041574](https://github.com/crevissepartners/projmux/commit/c0415743d313b55af695a50f0f465a3929d7fe97))
* **codex:** start the rollout scan alongside route resolution ([#891](https://github.com/crevissepartners/projmux/issues/891)) ([9af6e57](https://github.com/crevissepartners/projmux/commit/9af6e574b20791516f75dbcd1a7ef9d03c7845b1))
* **diagnostics:** persist detached SIGQUIT stacks ([#941](https://github.com/crevissepartners/projmux/issues/941)) ([76258f8](https://github.com/crevissepartners/projmux/commit/76258f861992bd3a36a0c18ce377c7898409f421))
* **doctor:** classify pool obligations whose Agent no longer exists ([#926](https://github.com/crevissepartners/projmux/issues/926)) ([c29034f](https://github.com/crevissepartners/projmux/commit/c29034f432a8d3aedd737e57392d3b1947cc6108))
* **doctor:** count every long-lived projmux child in the vintage census ([#927](https://github.com/crevissepartners/projmux/issues/927)) ([3409a0c](https://github.com/crevissepartners/projmux/commit/3409a0cb88f295c1bdf6845d6d17cbd418b44dce))
* **doctor:** dial the endpoint the codex broker actually published ([#901](https://github.com/crevissepartners/projmux/issues/901)) ([c899ea1](https://github.com/crevissepartners/projmux/commit/c899ea1dca8d4b65069ae1311c718418e7e726f1))
* **e2e:** align C01 reconnect authority invariant ([#862](https://github.com/crevissepartners/projmux/issues/862)) ([32784e7](https://github.com/crevissepartners/projmux/commit/32784e7ef17ccda89d17a01d2884995a7137be60))
* **e2e:** align local shard scheduling with CI ([#937](https://github.com/crevissepartners/projmux/issues/937)) ([7103586](https://github.com/crevissepartners/projmux/commit/710358600086b4f91d3b377836541c59f645edf6))
* **e2e:** bound local suite concurrency ([#860](https://github.com/crevissepartners/projmux/issues/860)) ([57f6969](https://github.com/crevissepartners/projmux/commit/57f6969ec6fad5dc6512ed7b7f1acdca06205e26))
* **hooks:** attribute codex hooks through the registry ([#916](https://github.com/crevissepartners/projmux/issues/916)) ([948d948](https://github.com/crevissepartners/projmux/commit/948d9489b763cb20aa3214c9bc743cc968d09b4c))
* **hooks:** let an attributed codex hook reach its pane ([#919](https://github.com/crevissepartners/projmux/issues/919)) ([2394c7f](https://github.com/crevissepartners/projmux/commit/2394c7f705caadbe6577be04158589bdea141c82))
* **hooks:** refuse an inherited pane identity for a foreign provider ([e39bd4a](https://github.com/crevissepartners/projmux/commit/e39bd4ae9b1d700cfae61de20f495e819cb26d16))
* **hooks:** stop discarding pane write failures ([#920](https://github.com/crevissepartners/projmux/issues/920)) ([86d1cdc](https://github.com/crevissepartners/projmux/commit/86d1cdc2d4128111ee631f84084b756d19051966))
* **ingest:** fold the ai-ingest reason column onto a closed vocabulary ([#922](https://github.com/crevissepartners/projmux/issues/922)) ([8fed1aa](https://github.com/crevissepartners/projmux/commit/8fed1aaee9487797f85e2a2d6d6af436601dbe39))
* **resume:** bound the claude resume scan to the displayed limit ([#924](https://github.com/crevissepartners/projmux/issues/924)) ([fc287c2](https://github.com/crevissepartners/projmux/commit/fc287c26fbbdbaf1be934afe348ec1cdaacc7b43))
* **resume:** separate an unfinished provider scan from a failed one ([#928](https://github.com/crevissepartners/projmux/issues/928)) ([e9553f8](https://github.com/crevissepartners/projmux/commit/e9553f876b595cb302bbac5879629c05997bafa8))
* **settings:** name the release channel toggle in Settings feedback ([#912](https://github.com/crevissepartners/projmux/issues/912)) ([af9b4d1](https://github.com/crevissepartners/projmux/commit/af9b4d1ee88ba178d736f3b0811fa4b7dea65ec9))
* **test:** make reliability oracles deterministic ([#857](https://github.com/crevissepartners/projmux/issues/857)) ([efe0802](https://github.com/crevissepartners/projmux/commit/efe0802ec2c568ca0be79c9a0ff489092a3310e8))
* **test:** pass smoke assertion needles as grep patterns ([#923](https://github.com/crevissepartners/projmux/issues/923)) ([2f62e92](https://github.com/crevissepartners/projmux/commit/2f62e920fb16d417b2be685ae0f65d85d2bc7fd5))
* **test:** restore the integration smoke executable bit ([#892](https://github.com/crevissepartners/projmux/issues/892)) ([78b12cf](https://github.com/crevissepartners/projmux/commit/78b12cfafacaeb6570ce8c2d5cb5e5d72be51c2f))
* **tmux:** route managed Agent pane projections ([#934](https://github.com/crevissepartners/projmux/issues/934)) ([1db77d7](https://github.com/crevissepartners/projmux/commit/1db77d7b79c8a33c4b73cecbfc0e78af43f1513c))
* **tmux:** route shared AI pane option writes ([#925](https://github.com/crevissepartners/projmux/issues/925)) ([5e38dfb](https://github.com/crevissepartners/projmux/commit/5e38dfb74672fbe39f52b62c970cb8434b74559c))
* **update:** replace the exact active executable on go installs ([#951](https://github.com/crevissepartners/projmux/issues/951)) ([9fc92c4](https://github.com/crevissepartners/projmux/commit/9fc92c483cc0bca7a5449ac0000f7bb79e2b6519))


### Miscellaneous Chores

* **release:** declare the agent message wait removal as breaking ([7874c63](https://github.com/crevissepartners/projmux/commit/7874c6316f2dca51399bc883eceb6c098d7f4442))

## [0.14.2](https://github.com/crevissepartners/projmux/compare/v0.14.1...v0.14.2) (2026-08-30)


### Features

* **codex:** add actionable install capability guidance ([#845](https://github.com/crevissepartners/projmux/issues/845)) ([5de06b9](https://github.com/crevissepartners/projmux/commit/5de06b9bbcadd38a634bbec639ae2b51e0045fbe))
* **lifecycle:** record project stop interruption provenance ([365c724](https://github.com/crevissepartners/projmux/commit/365c72464bd0fbb23f6f4384859ab9aef290dcfc))
* **lifecycle:** restrict Continue replay to interrupted agents ([45f74f0](https://github.com/crevissepartners/projmux/commit/45f74f00e7dbf825b0a6a81eb0ba5238662ba176))
* **sidebar:** default closed Project startup to both actions ([#840](https://github.com/crevissepartners/projmux/issues/840)) ([5274b52](https://github.com/crevissepartners/projmux/commit/5274b5220a26d86c147ce4ec46d03f3ea88643c8))


### Bug Fixes

* **codex:** stabilize native reconnect control and status ([#853](https://github.com/crevissepartners/projmux/issues/853)) ([29c960c](https://github.com/crevissepartners/projmux/commit/29c960c8c667e7014bb0dfad4a74ec5ad443dfb2))
* **lifecycle:** preserve picker-created agent session continuity ([#849](https://github.com/crevissepartners/projmux/issues/849)) ([c5ebb13](https://github.com/crevissepartners/projmux/commit/c5ebb13ac228ba6e7a78d77f2ca2d1f9624f8ef0))
* **picker:** compact resume footer status ([#854](https://github.com/crevissepartners/projmux/issues/854)) ([2bc8c38](https://github.com/crevissepartners/projmux/commit/2bc8c3876fd7764924ca3b57dfee39648f58836d))
* **picker:** improve resume picker trust and readability ([#852](https://github.com/crevissepartners/projmux/issues/852)) ([7a74f28](https://github.com/crevissepartners/projmux/commit/7a74f28e4a514e35df59a496deb685e8822b4092))
* **welcome:** recommend projmux quit for shell exit ([#842](https://github.com/crevissepartners/projmux/issues/842)) ([0d1e84b](https://github.com/crevissepartners/projmux/commit/0d1e84b47df3924a661e15957f1b94e9a11bd0d8))

## [0.14.1](https://github.com/crevissepartners/projmux/compare/v0.14.0...v0.14.1) (2026-08-29)


### Bug Fixes

* **e2e:** await L08 controller quiescence ([#839](https://github.com/crevissepartners/projmux/issues/839)) ([fba8700](https://github.com/crevissepartners/projmux/commit/fba870024dbbed36ba9ee3e8176575b8dbddd4b4))
* **release:** force tags for draft releases ([#837](https://github.com/crevissepartners/projmux/issues/837)) ([c2f84b9](https://github.com/crevissepartners/projmux/commit/c2f84b9ccf1fdbfeb0ac05c357666e7fdb163c72))

## [0.14.0](https://github.com/crevissepartners/projmux/compare/v0.13.1...v0.14.0) (2026-08-29)


### ⚠ BREAKING CHANGES

* **codex:** require native authority for prompted Codex creates ([#816](https://github.com/crevissepartners/projmux/issues/816))

### Features

* **codex:** add broker runtime discovery and authenticated local IPC ([#813](https://github.com/crevissepartners/projmux/issues/813)) ([7109c5c](https://github.com/crevissepartners/projmux/commit/7109c5c328f5fb34c7de00c879f862d2663b6d2e))
* **codex:** add broker-facing app-server protocol contract ([#806](https://github.com/crevissepartners/projmux/issues/806)) ([50689e3](https://github.com/crevissepartners/projmux/commit/50689e37988f348f6a6e1742823eeb4ff7a2a234))
* **codex:** add endpoint broker core and binding isolation ([#812](https://github.com/crevissepartners/projmux/issues/812)) ([aa8a3c6](https://github.com/crevissepartners/projmux/commit/aa8a3c6e972a3f63ad768d82fb0baac980e83756))
* **codex:** require native authority for prompted Codex creates ([#816](https://github.com/crevissepartners/projmux/issues/816)) ([e1e0931](https://github.com/crevissepartners/projmux/commit/e1e0931f33b048c197d5b7826e0f5d0d20526bc8))
* **codex:** retire the per-Agent native observer ([#818](https://github.com/crevissepartners/projmux/issues/818)) ([0ec262c](https://github.com/crevissepartners/projmux/commit/0ec262c62e7420581cf2b9653921d39e009964d1))
* **codex:** route native lifecycle and control through the endpoint broker ([#814](https://github.com/crevissepartners/projmux/issues/814)) ([892a006](https://github.com/crevissepartners/projmux/commit/892a006fc67e35206c37f8d46b716b04965c8435))


### Bug Fixes

* **codex:** gate thread/resume on the negotiated experimental capability ([#809](https://github.com/crevissepartners/projmux/issues/809)) ([de88946](https://github.com/crevissepartners/projmux/commit/de88946b6bc77b4f4b1efd526e41a36e5538c80b))
* **hooks:** preserve Codex hook trust state ([#807](https://github.com/crevissepartners/projmux/issues/807)) ([5c125e4](https://github.com/crevissepartners/projmux/commit/5c125e45bfb64e10a77227efd8742596e3d2e000))
* **metadata:** acquire the registry lock by deadline instead of attempts ([#832](https://github.com/crevissepartners/projmux/issues/832)) ([222fba0](https://github.com/crevissepartners/projmux/commit/222fba08a60598b3d351c728ee14a5914f4ca63c))
* **switch:** re-adjudicate sidebar startup mode for unregistered roots ([#825](https://github.com/crevissepartners/projmux/issues/825)) ([10a49ac](https://github.com/crevissepartners/projmux/commit/10a49ac71375c3e7bc7c1e600f970f611fc0b391))
* **switch:** route sidebar runtime stop through the explicit anchor ([#811](https://github.com/crevissepartners/projmux/issues/811)) ([5a275fa](https://github.com/crevissepartners/projmux/commit/5a275fa535139412001ae65c5f7d86d7622a7441))
* **update:** pick the availability source from the install channel ([#834](https://github.com/crevissepartners/projmux/issues/834)) ([45d2b6f](https://github.com/crevissepartners/projmux/commit/45d2b6f44ec8ceb09c254fec26b8fe2465e4f4d1))
* **update:** verify the installed version after apply ([#828](https://github.com/crevissepartners/projmux/issues/828)) ([3969546](https://github.com/crevissepartners/projmux/commit/3969546319386a73323aeb93d2a9b9fbffc2f407))

## [0.13.1](https://github.com/crevissepartners/projmux/compare/v0.13.0...v0.13.1) (2026-08-28)


### Features

* **quit:** save managed Project snapshots before shutdown ([#786](https://github.com/crevissepartners/projmux/issues/786)) ([d4fada9](https://github.com/crevissepartners/projmux/commit/d4fada92943c12299ff397df993ab1e16e7eb460))


### Bug Fixes

* **agent:** converge native control epochs on the exact socket ([#798](https://github.com/crevissepartners/projmux/issues/798)) ([0c99778](https://github.com/crevissepartners/projmux/commit/0c99778c2575a6dde8042033cebd5e5f385bc80c))
* **attention:** resolve omitted target to the active pane ([#785](https://github.com/crevissepartners/projmux/issues/785)) ([93aa1b0](https://github.com/crevissepartners/projmux/commit/93aa1b054bf5993c56d39f8065925841a34226df))
* **cli:** converge selectorless invocation authority ([#793](https://github.com/crevissepartners/projmux/issues/793)) ([449ce70](https://github.com/crevissepartners/projmux/commit/449ce706ec732825d9ae5f69a29af7dc146d7c9f))
* **codex:** diagnose app-server install topology ([#782](https://github.com/crevissepartners/projmux/issues/782)) ([394237e](https://github.com/crevissepartners/projmux/commit/394237e38c08ce06a62e5ca66882d0fa0f91a98e))
* **codex:** distinguish unmanaged app-server readiness ([#803](https://github.com/crevissepartners/projmux/issues/803)) ([ad6bb83](https://github.com/crevissepartners/projmux/commit/ad6bb831435fdb8a3b0fc1f826fcf466a1c77f01))
* **codex:** parse live control binding from tmux safely ([#804](https://github.com/crevissepartners/projmux/issues/804)) ([d37edf3](https://github.com/crevissepartners/projmux/commit/d37edf3714007ab06f7ef281dd67f2c0d2e858e0))
* **codex:** preserve empty-prompt create fallback ([#788](https://github.com/crevissepartners/projmux/issues/788)) ([5b8405f](https://github.com/crevissepartners/projmux/commit/5b8405f287f07c0a5050554996615e4539f20cbb))
* **codex:** recover native observers after app-server replacement ([#805](https://github.com/crevissepartners/projmux/issues/805)) ([af79603](https://github.com/crevissepartners/projmux/commit/af7960361c85e7d7cbb3a1247b366a1e8b53c75f))
* **codex:** supervise native lifecycle observer startup ([#800](https://github.com/crevissepartners/projmux/issues/800)) ([cf26c26](https://github.com/crevissepartners/projmux/commit/cf26c26e0445d6806d55620fd3c8ff9a314d9f45))
* **lifecycle:** reconcile stale dead agent panes at startup ([#802](https://github.com/crevissepartners/projmux/issues/802)) ([258c432](https://github.com/crevissepartners/projmux/commit/258c43267ebc3b53ff4f9f85703424dbad8f0321))
* **lifecycle:** replay exhausted clean-exit events ([#801](https://github.com/crevissepartners/projmux/issues/801)) ([63f78b9](https://github.com/crevissepartners/projmux/commit/63f78b92028317cf5bf1c18459e29aa5e1f4a028))
* **lifecycle:** separate stable identity from tmux locators ([#784](https://github.com/crevissepartners/projmux/issues/784)) ([e3d1190](https://github.com/crevissepartners/projmux/commit/e3d11902bb726bb9cd08dbbb68f13166b01dff0b))
* **metadata:** converge concurrent create lock ownership ([#797](https://github.com/crevissepartners/projmux/issues/797)) ([c50dca4](https://github.com/crevissepartners/projmux/commit/c50dca49f71cb16d1c7fd63c9a2199e064a4899f))
* **runtime:** diagnose pre-0.13 socket marker migration ([#779](https://github.com/crevissepartners/projmux/issues/779)) ([8da992c](https://github.com/crevissepartners/projmux/commit/8da992cdc7062a27617e641cf2fa7d17754d1e0d))
* **switch:** distinguish live and active window tabs ([#789](https://github.com/crevissepartners/projmux/issues/789)) ([3e2098c](https://github.com/crevissepartners/projmux/commit/3e2098c20f963fa496a51fe2a3026389c1d8fcf7))
* **switch:** make sidebar anchor transport explicit ([#780](https://github.com/crevissepartners/projmux/issues/780)) ([5b56f00](https://github.com/crevissepartners/projmux/commit/5b56f00601578089f7883ef70f45d12ec928f41b))
* **update:** close marker migration publication gap ([#783](https://github.com/crevissepartners/projmux/issues/783)) ([e4dd355](https://github.com/crevissepartners/projmux/commit/e4dd3554d9b7923c206fa8892812b75cfe8a9c1c))

## [0.13.0](https://github.com/crevissepartners/projmux/compare/v0.12.2...v0.13.0) (2026-08-26)


### ⚠ BREAKING CHANGES

* **projects:** discovery no longer registers Projects, and the pin file format changed. See docs/upgrading.md for the bootstrap routes, the per-line migration outcomes, and the ambiguity refusal.
* **create:** the runtime-only current-Window split that `create pane|agent|<provider>` performed without `--project` is removed. Those invocations now create Registry resources under the active managed Project, run detached, and refuse where no managed Project resolves. See docs/upgrading.md for the per-invocation migration table.
* **cli:** current, kill, notify, sessions, session-state, tag, upgrade, and usage are no longer dispatchable top-level commands; use their canonical replacements documented in the retirement ledger.

### Features

* **agent:** add bounded Codex progress projection ([#748](https://github.com/crevissepartners/projmux/issues/748)) ([91a76cc](https://github.com/crevissepartners/projmux/commit/91a76cc742f1f44c917beb7fd4a7d370830540d8))
* **agent:** add exact Codex control and approvals ([#747](https://github.com/crevissepartners/projmux/issues/747)) ([f04ac2c](https://github.com/crevissepartners/projmux/commit/f04ac2c3ac0102e17d8f0dca8fb0d7087fde93a6))
* **ai:** add fast conversation previews to resume picker ([#745](https://github.com/crevissepartners/projmux/issues/745)) ([8d99294](https://github.com/crevissepartners/projmux/commit/8d99294e58b9c691efc376b6cb25716ca036d8c8))
* **ai:** render resume provider status as chrome ([#757](https://github.com/crevissepartners/projmux/issues/757)) ([a7a70f3](https://github.com/crevissepartners/projmux/commit/a7a70f37b78d2ea404ae1edf9f4a96839e0a2e6b))
* **ai:** stabilize resume picker detail dock ([#760](https://github.com/crevissepartners/projmux/issues/760)) ([2e521fd](https://github.com/crevissepartners/projmux/commit/2e521fdda289f7f80275868b23ea66ced9d46199))
* **cli:** retire compatibility command surface ([#666](https://github.com/crevissepartners/projmux/issues/666)) ([d12d8ac](https://github.com/crevissepartners/projmux/commit/d12d8ac54f03b3d86caca9a93a589270f4ec6214))
* **codex:** add app-server compatibility bridge ([#725](https://github.com/crevissepartners/projmux/issues/725)) ([0c3ff6a](https://github.com/crevissepartners/projmux/commit/0c3ff6ab517d21563655b10a0648e8d1eff0d426))
* **codex:** add capability-driven model and review actions ([#730](https://github.com/crevissepartners/projmux/issues/730)) ([05ec1fa](https://github.com/crevissepartners/projmux/commit/05ec1faef873bd1730a7f761c4c231da33302b6c))
* **codex:** add local daemon lifecycle readiness ([#727](https://github.com/crevissepartners/projmux/issues/727)) ([98c56f7](https://github.com/crevissepartners/projmux/commit/98c56f7adc5ce3fb4b596a721eedbdb52bfe18eb))
* **codex:** add native conversation catalog ([664d124](https://github.com/crevissepartners/projmux/commit/664d124c7051461ac2b217ecb929d8ad7f0ed972))
* **codex:** bind native threads to agent generations ([#734](https://github.com/crevissepartners/projmux/issues/734)) ([86bae5f](https://github.com/crevissepartners/projmux/commit/86bae5f93d68d6c9a9e8c2de0e69446625a773c2))
* **codex:** project native lifecycle and attention ([#741](https://github.com/crevissepartners/projmux/issues/741)) ([14afd0b](https://github.com/crevissepartners/projmux/commit/14afd0bda40ca049dbe86f96f341f165143a5cb0))
* **codex:** use native account rate limits ([cc49785](https://github.com/crevissepartners/projmux/commit/cc497856bc772ec718ed9339d636e895eedb9a33))
* **create:** make create resource-first on every spelling ([#691](https://github.com/crevissepartners/projmux/issues/691)) ([105be53](https://github.com/crevissepartners/projmux/commit/105be536c657e5f03aeb765e19ed7778469324f9))
* **doctor:** audit registry materialization invariants ([#709](https://github.com/crevissepartners/projmux/issues/709)) ([aae6781](https://github.com/crevissepartners/projmux/commit/aae6781c7ed1a73a9616ebf413f27ef79c7dc6ec))
* **lifecycle:** add generation-safe termination evidence ([#695](https://github.com/crevissepartners/projmux/issues/695)) ([8211c78](https://github.com/crevissepartners/projmux/commit/8211c78f6b7ea9fa60bd14c91e69b0406eb88ea6))
* **lifecycle:** cascade clean pane exits ([#739](https://github.com/crevissepartners/projmux/issues/739)) ([1382b96](https://github.com/crevissepartners/projmux/commit/1382b96e1aef1d47ca372b60fd609b172a27a5c2))
* **lifecycle:** cascade clean project exits ([#740](https://github.com/crevissepartners/projmux/issues/740)) ([c9b3d23](https://github.com/crevissepartners/projmux/commit/c9b3d231bcbd775c9c18436aa30308f1485e2c94))
* **lifecycle:** close clean last-pane windows ([#768](https://github.com/crevissepartners/projmux/issues/768)) ([3322b5f](https://github.com/crevissepartners/projmux/commit/3322b5f7b0c247c9ad206807d7a1ec817b07836e))
* **lifecycle:** define runtime teardown authority kernel ([#737](https://github.com/crevissepartners/projmux/issues/737)) ([9869c0c](https://github.com/crevissepartners/projmux/commit/9869c0c6fbfc369ccea4f742f4f1e15c93cc0e3d))
* **lifecycle:** journal termination evidence ([7e06627](https://github.com/crevissepartners/projmux/commit/7e06627778897d1d3349bf963cce4ae701488ea3))
* **lifecycle:** preserve Window identity across anchor exit ([bfac751](https://github.com/crevissepartners/projmux/commit/bfac751e45360999be8695cc47f17260e38a18da))
* **lifecycle:** reconcile exits into registry state ([#697](https://github.com/crevissepartners/projmux/issues/697)) ([e49234b](https://github.com/crevissepartners/projmux/commit/e49234b27fae074bf31f24f1bd595d7973ce3410))
* **lifecycle:** separate runtime stop and fresh identity ([#770](https://github.com/crevissepartners/projmux/issues/770)) ([dcffa5d](https://github.com/crevissepartners/projmux/commit/dcffa5daa6108bfdf2d437e9c1ab8097b3bd8454))
* **metadata:** finalize Window anchor schema ([#754](https://github.com/crevissepartners/projmux/issues/754)) ([8f97471](https://github.com/crevissepartners/projmux/commit/8f97471674bb0724acefa677d0586be730061a17))
* **projects:** split discovery and pin authority ([#694](https://github.com/crevissepartners/projmux/issues/694)) ([6c68966](https://github.com/crevissepartners/projmux/commit/6c6896692a37a484ae75c97fad1d9f2791204544))
* **reconcile:** enforce recovery authority ladder ([#714](https://github.com/crevissepartners/projmux/issues/714)) ([21129d4](https://github.com/crevissepartners/projmux/commit/21129d4fd3e86a573a663b2bc26f030eda2d0bd6))
* **reconcile:** make authorship promotion atomic ([#762](https://github.com/crevissepartners/projmux/issues/762)) ([2eaa6d8](https://github.com/crevissepartners/projmux/commit/2eaa6d81037f2d1e34fca74426e154c5402afffb))
* **registry:** add command-scoped controller kernel ([#688](https://github.com/crevissepartners/projmux/issues/688)) ([3d103b3](https://github.com/crevissepartners/projmux/commit/3d103b30f45a1f4fb2c69e766746f5056fb10069))
* **registry:** add degraded recovery mode ([d09208b](https://github.com/crevissepartners/projmux/commit/d09208b4650ead88e6ddd61459877b5e50942e12))
* **registry:** add durable recovery envelope ([#685](https://github.com/crevissepartners/projmux/issues/685)) ([cacc7f5](https://github.com/crevissepartners/projmux/commit/cacc7f560396692e805423646b3703ee89e3a01b))
* **registry:** add guarded registry recovery ([#686](https://github.com/crevissepartners/projmux/issues/686)) ([6ec0490](https://github.com/crevissepartners/projmux/commit/6ec0490f12ff5277b3916a434aa3133344701e11))
* **registry:** add resolved resource graph ([#687](https://github.com/crevissepartners/projmux/issues/687)) ([8fb36dd](https://github.com/crevissepartners/projmux/commit/8fb36dd3dde00819606858969d99dce18d2e4e2b))
* **registry:** add schema v2 invariant repair ([#726](https://github.com/crevissepartners/projmux/issues/726)) ([1ebfd9f](https://github.com/crevissepartners/projmux/commit/1ebfd9f27bf56c25e849695a5c6122c485b2547e))
* **registry:** classify resource divergence ([3dc8d24](https://github.com/crevissepartners/projmux/commit/3dc8d2441647f4be8bfdaadac8b982323e20790d))
* **registry:** let an app-owned control session own Windows and Panes ([#702](https://github.com/crevissepartners/projmux/issues/702)) ([502b8ac](https://github.com/crevissepartners/projmux/commit/502b8ac084193487ccf22aadd4c00de01d74b8b7))
* **resources:** make Window consumers anchor-aware ([71c11a3](https://github.com/crevissepartners/projmux/commit/71c11a3c9adcc476afb9073fc6b5110bb170192d))
* **runtime:** add exact runtime diagnostics ([#689](https://github.com/crevissepartners/projmux/issues/689)) ([00f70cd](https://github.com/crevissepartners/projmux/commit/00f70cdbbe6e14eb524bb3a285d471d899ee3f26))
* **selector:** scope singular references to the active project ([#698](https://github.com/crevissepartners/projmux/issues/698)) ([1df6544](https://github.com/crevissepartners/projmux/commit/1df65441728c1fab2a4b1a5ad58f591fa38740c6))
* **snapshot:** close Window projection and startup ([#765](https://github.com/crevissepartners/projmux/issues/765)) ([04ed9c5](https://github.com/crevissepartners/projmux/commit/04ed9c512f3eaa824b3e7f4a85e1c8e4a0b493f2))
* **snapshot:** project snapshots into registry desired state ([11af573](https://github.com/crevissepartners/projmux/commit/11af573b10446cd7bd76a0d0c3748069c7c6d351))
* **startup:** add a fresh-start row that prunes a closed Project before opening it ([#703](https://github.com/crevissepartners/projmux/issues/703)) ([0aef687](https://github.com/crevissepartners/projmux/commit/0aef6873df3043166cbdc277c8d4f76040e33290))
* **startup:** replay agents when materializing a closed Project topology ([#701](https://github.com/crevissepartners/projmux/issues/701)) ([8883bd4](https://github.com/crevissepartners/projmux/commit/8883bd48af72eb16c58af86ebe45d0e27ea773d5))
* **switch:** show the Alt-1 Runtime row only when needed ([#735](https://github.com/crevissepartners/projmux/issues/735)) ([d4c18ba](https://github.com/crevissepartners/projmux/commit/d4c18bab72b36f3bda17cb7c67bb5cab1c923322))
* **ui:** make primary navigation registry-first ([#690](https://github.com/crevissepartners/projmux/issues/690)) ([d9f63da](https://github.com/crevissepartners/projmux/commit/d9f63da4c9944e9474f4345ddc3bc6f6a6c8ad28))


### Bug Fixes

* **agent:** converge exact launch outcomes ([#719](https://github.com/crevissepartners/projmux/issues/719)) ([00c23f0](https://github.com/crevissepartners/projmux/commit/00c23f0513a208b14a74c9907773243f5928a69b))
* **agent:** converge exact launch outcomes ([#720](https://github.com/crevissepartners/projmux/issues/720)) ([bac8f84](https://github.com/crevissepartners/projmux/commit/bac8f8495cf40588a2f54571448e243065216601))
* **agent:** converge exact launch outcomes ([#721](https://github.com/crevissepartners/projmux/issues/721)) ([297b195](https://github.com/crevissepartners/projmux/commit/297b195663fedf1497a8dd091934b14ebdaa02a9))
* **agent:** preserve Claude prompt after workspace roots ([#693](https://github.com/crevissepartners/projmux/issues/693)) ([20e33cb](https://github.com/crevissepartners/projmux/commit/20e33cb3ae67f141975a532ee46b66c7899a3477))
* **agent:** preserve native Codex mutation route authority ([#773](https://github.com/crevissepartners/projmux/issues/773)) ([f34c72a](https://github.com/crevissepartners/projmux/commit/f34c72a8b06910e406297dfbf771a2bfdb47cb7c))
* **agent:** preserve native Codex mutation route authority ([#775](https://github.com/crevissepartners/projmux/issues/775)) ([b68a72f](https://github.com/crevissepartners/projmux/commit/b68a72ff625070f005561691d837c0e14cc9c2a9))
* **agent:** target provider pane titles exactly ([b68a72f](https://github.com/crevissepartners/projmux/commit/b68a72ff625070f005561691d837c0e14cc9c2a9))
* **ai:** continue bounded Codex resume discovery ([#746](https://github.com/crevissepartners/projmux/issues/746)) ([31ab1ac](https://github.com/crevissepartners/projmux/commit/31ab1ac4eed797810729a1ce54a28e46f3805c3a))
* **ai:** preserve matching Codex rows at resume cutoff ([#753](https://github.com/crevissepartners/projmux/issues/753)) ([1062753](https://github.com/crevissepartners/projmux/commit/106275376cb3bd4831a12f8bd50a4707fcad0976))
* **ai:** prioritize conversation identity in resume picker ([#744](https://github.com/crevissepartners/projmux/issues/744)) ([d33e759](https://github.com/crevissepartners/projmux/commit/d33e7593b00715275aa7181312ccec2ea6513773))
* **ai:** render resume picker from one settled summary snapshot ([#751](https://github.com/crevissepartners/projmux/issues/751)) ([c50728f](https://github.com/crevissepartners/projmux/commit/c50728f34f1e0acc05b76efccb6ece4b410ba51a))
* **ai:** render resume provider status in footer ([#758](https://github.com/crevissepartners/projmux/issues/758)) ([95a8458](https://github.com/crevissepartners/projmux/commit/95a8458b650d4796708be70de9c39dec105d3874))
* **ai:** settle Codex fallback within resume snapshot budget ([#752](https://github.com/crevissepartners/projmux/issues/752)) ([07dfcc1](https://github.com/crevissepartners/projmux/commit/07dfcc190567f244d19de4125a996ca384a4cc71))
* **codex:** make capability selection an advanced action ([#731](https://github.com/crevissepartners/projmux/issues/731)) ([561760b](https://github.com/crevissepartners/projmux/commit/561760b61e421a7b143b336104a7f37ea55b1643))
* **control:** close control-root operation parity ([#723](https://github.com/crevissepartners/projmux/issues/723)) ([0e92cb0](https://github.com/crevissepartners/projmux/commit/0e92cb02f89e98b3e5a29a8788933a26e3709a6c))
* **control:** converge declared control-session identity ([#717](https://github.com/crevissepartners/projmux/issues/717)) ([57d00ac](https://github.com/crevissepartners/projmux/commit/57d00acf379ce1c3b2a24aaa199e82ee7ea8bd36))
* **control:** route Home create through canonical intents ([#718](https://github.com/crevissepartners/projmux/issues/718)) ([61c56cb](https://github.com/crevissepartners/projmux/commit/61c56cb5a29eba075b4388a01c965d146ec69f26))
* **control:** scope reads to active control root ([#722](https://github.com/crevissepartners/projmux/issues/722)) ([c7bfd13](https://github.com/crevissepartners/projmux/commit/c7bfd13270966db3c04ecb836c2802d2050628e4))
* **delete:** report the socket the delete actually used ([#696](https://github.com/crevissepartners/projmux/issues/696)) ([8b84dc5](https://github.com/crevissepartners/projmux/commit/8b84dc5a9bffac24c53bf50a4ae4c9a892db14f3))
* **delete:** support offline pane and agent cleanup ([#738](https://github.com/crevissepartners/projmux/issues/738)) ([785d61b](https://github.com/crevissepartners/projmux/commit/785d61bfbd8c3532a085e66384a2e7cdb45c70ca))
* **lifecycle:** bind canonical windows for clean exit ([#772](https://github.com/crevissepartners/projmux/issues/772)) ([eb5d171](https://github.com/crevissepartners/projmux/commit/eb5d171939c8a6fa491b3a8e623f28c5fdd31906))
* **lifecycle:** close early provider-exit authority ([#771](https://github.com/crevissepartners/projmux/issues/771)) ([de52d15](https://github.com/crevissepartners/projmux/commit/de52d15dc8d57ce08f6c55bdf66a702028d8e274))
* **lifecycle:** converge clean agent pane exits ([#766](https://github.com/crevissepartners/projmux/issues/766)) ([fc04577](https://github.com/crevissepartners/projmux/commit/fc04577e7b5908ecb3d73f3694d32d174c519ac3))
* **lifecycle:** disambiguate reused pane handles ([#776](https://github.com/crevissepartners/projmux/issues/776)) ([ffdc627](https://github.com/crevissepartners/projmux/commit/ffdc6276e99fdf588d7cf40e17965bb736f3e9aa))
* **lifecycle:** retry drained controller events ([#774](https://github.com/crevissepartners/projmux/issues/774)) ([45bc532](https://github.com/crevissepartners/projmux/commit/45bc53200a7ee15450967b1564d751c30fe88daa))
* **open:** mirror Project identity when a first open mints the session ([#704](https://github.com/crevissepartners/projmux/issues/704)) ([9cd36e4](https://github.com/crevissepartners/projmux/commit/9cd36e4e218914bb9d2148acd5c819c6796a2701))
* **reconcile:** contain canonical shell agent markers ([#759](https://github.com/crevissepartners/projmux/issues/759)) ([7b622a8](https://github.com/crevissepartners/projmux/commit/7b622a8e34953b110a2bc734ab04cc4b2307e3b9))
* **reconcile:** contain home dual-root claims ([#756](https://github.com/crevissepartners/projmux/issues/756)) ([707a2db](https://github.com/crevissepartners/projmux/commit/707a2db84ac4128a0ddbe3a5ac8e0d28707167bc))
* **reconcile:** keep control-owned graphs in the commit projection ([f565880](https://github.com/crevissepartners/projmux/commit/f565880149f449b43f2173ad0999acb02d4cc936))
* **reconcile:** keep the commit projection valid when a control session owns Windows ([#705](https://github.com/crevissepartners/projmux/issues/705)) ([f565880](https://github.com/crevissepartners/projmux/commit/f565880149f449b43f2173ad0999acb02d4cc936))
* **reconcile:** preserve Registry during automatic recovery ([#715](https://github.com/crevissepartners/projmux/issues/715)) ([5f72663](https://github.com/crevissepartners/projmux/commit/5f7266381afea1a29e588544d8569d53d248f163))
* **registry:** preserve root-kind projection parity ([#710](https://github.com/crevissepartners/projmux/issues/710)) ([2852a42](https://github.com/crevissepartners/projmux/commit/2852a427ec6f911fec1d09a93d8e4bde09cbd980))
* **registry:** reclaim a Window primaryPaneRef when a Pane returns ([#707](https://github.com/crevissepartners/projmux/issues/707)) ([b355800](https://github.com/crevissepartners/projmux/commit/b35580003fac2cd15d6770e597f1fef647540175))
* **shell:** allow fresh control-session bootstrap ([#749](https://github.com/crevissepartners/projmux/issues/749)) ([adbb216](https://github.com/crevissepartners/projmux/commit/adbb2168a5df1392241ca4e29ba9d46ebb541571))
* **shell:** preserve typed cold-start tmux failures ([#761](https://github.com/crevissepartners/projmux/issues/761)) ([afdac92](https://github.com/crevissepartners/projmux/commit/afdac923a6a38023ea95c01a09175afab5874c12))
* **split:** anchor popup-originated splits to the origin pane ([#700](https://github.com/crevissepartners/projmux/issues/700)) ([957b02c](https://github.com/crevissepartners/projmux/commit/957b02c541823d05ffc9e910452cf3974b9c3ecc))
* **startup:** skip refused items instead of refusing the whole Project ([#708](https://github.com/crevissepartners/projmux/issues/708)) ([e55da52](https://github.com/crevissepartners/projmux/commit/e55da5247a05b7f1347bb93a6dd49ffa3365e55d))
* **switch:** preserve detached sidebar open failures ([#750](https://github.com/crevissepartners/projmux/issues/750)) ([aa35fcc](https://github.com/crevissepartners/projmux/commit/aa35fccbd333b306d890dd8f5f292666a2f87a2c))
* **switch:** rebind sidebar anchor after origin stop ([#778](https://github.com/crevissepartners/projmux/issues/778)) ([7f044a0](https://github.com/crevissepartners/projmux/commit/7f044a0a968e6f65b4e2f9ac6554a54ed3ee5848))
* **tmux:** converge interactive run-shell output channels ([#767](https://github.com/crevissepartners/projmux/issues/767)) ([217bdc3](https://github.com/crevissepartners/projmux/commit/217bdc32f51f36914625df92bfb17de7abe1e03d))
* **tmux:** route pane menu through managed intents ([#711](https://github.com/crevissepartners/projmux/issues/711)) ([7423032](https://github.com/crevissepartners/projmux/commit/7423032719fd086e7cfee87ed635e77e1fefa08b))
* **ui:** avoid nested native theme deadlock ([#729](https://github.com/crevissepartners/projmux/issues/729)) ([186d5a4](https://github.com/crevissepartners/projmux/commit/186d5a44dc0895a65446ea99b621ff899e8ee491))
* **ui:** order project sidebar rows by presentation tier ([#692](https://github.com/crevissepartners/projmux/issues/692)) ([b695776](https://github.com/crevissepartners/projmux/commit/b69577648eaaeb8a5c0b35edc09e85f53efcb69c))
* **usage:** hide Codex 5h window by default ([#777](https://github.com/crevissepartners/projmux/issues/777)) ([10424ef](https://github.com/crevissepartners/projmux/commit/10424ef8e15ee4f6649cd79894f8165d32fa86e6))
* **usage:** make native Codex the default identity ([#743](https://github.com/crevissepartners/projmux/issues/743)) ([982508a](https://github.com/crevissepartners/projmux/commit/982508a6f307888800a3524615cb465e781787df))

## [0.12.2](https://github.com/crevissepartners/projmux/compare/v0.12.1...v0.12.2) (2026-08-18)


### Features

* **cli:** add resource scope short options ([#679](https://github.com/crevissepartners/projmux/issues/679)) ([bda9792](https://github.com/crevissepartners/projmux/commit/bda97921737f96877e944c0d666135e2d34fbeee))
* **reconcile:** materialize registry topology ([#681](https://github.com/crevissepartners/projmux/issues/681)) ([69a5a39](https://github.com/crevissepartners/projmux/commit/69a5a39cb332f4cc05cf9023d62124edfa2d0b81))
* **settings:** add directional hierarchy navigation ([#677](https://github.com/crevissepartners/projmux/issues/677)) ([3673c09](https://github.com/crevissepartners/projmux/commit/3673c0907e041f783ae1d12a6710f029177c765a))
* **startup:** materialize Registry topology for closed Projects ([#682](https://github.com/crevissepartners/projmux/issues/682)) ([e75c476](https://github.com/crevissepartners/projmux/commit/e75c476145fb7320877c8a3b8aeb340035a4015d))


### Bug Fixes

* **create:** prevent foreign window identity contamination ([#680](https://github.com/crevissepartners/projmux/issues/680)) ([bc51d4d](https://github.com/crevissepartners/projmux/commit/bc51d4dedc8746c42b86d2d9e734d754d5347bd8))
* **delete:** allow offline window canonical removal ([#683](https://github.com/crevissepartners/projmux/issues/683)) ([8e7e560](https://github.com/crevissepartners/projmux/commit/8e7e560952463cdf3c17a8edcd675cf0e1aa05cd))
* **resources:** remove impossible multiple-project group ([#676](https://github.com/crevissepartners/projmux/issues/676)) ([bf86bbd](https://github.com/crevissepartners/projmux/commit/bf86bbda104d629c332dd53450ddadcf7d3a0874))

## [0.12.1](https://github.com/crevissepartners/projmux/compare/v0.12.0...v0.12.1) (2026-08-17)


### Bug Fixes

* **cli:** eliminate compiled legacy ingest literal ([#673](https://github.com/crevissepartners/projmux/issues/673)) ([99413fe](https://github.com/crevissepartners/projmux/commit/99413fecefac338e178dd5067576c3619d62a194))
* **tmux:** restore generated popup routes ([#675](https://github.com/crevissepartners/projmux/issues/675)) ([035bf67](https://github.com/crevissepartners/projmux/commit/035bf67c60cd14986a47725df1cca1163e7cf695))

## [0.12.0](https://github.com/crevissepartners/projmux/compare/v0.11.1...v0.12.0) (2026-08-17)


### ⚠ BREAKING CHANGES

* **cli:** remove legacy AI ingest compatibility ([#671](https://github.com/crevissepartners/projmux/issues/671))

### Features

* **cli:** remove legacy AI ingest compatibility ([#671](https://github.com/crevissepartners/projmux/issues/671)) ([8985159](https://github.com/crevissepartners/projmux/commit/8985159975ed6ae270c14d2bf4f0d1d9165b069b))

## [0.11.1](https://github.com/crevissepartners/projmux/compare/v0.11.0...v0.11.1) (2026-08-17)


### Features

* **agents:** own interaction and launch readiness ([#668](https://github.com/crevissepartners/projmux/issues/668)) ([341f2c0](https://github.com/crevissepartners/projmux/commit/341f2c07b782adf6c54806abcad377d7eae5800b))


### Bug Fixes

* **update:** preserve legacy updater handoff ([#670](https://github.com/crevissepartners/projmux/issues/670)) ([0e3ee6d](https://github.com/crevissepartners/projmux/commit/0e3ee6d403bccca2ce344055db0468a2d0a75bb0))

## [0.11.0](https://github.com/crevissepartners/projmux/compare/v0.10.1...v0.11.0) (2026-08-17)


### ⚠ BREAKING CHANGES

* **cli:** retire legacy compatibility routes ([#667](https://github.com/crevissepartners/projmux/issues/667))
* **cli:** `delete window|pane|agent` with no selector no longer addresses the whole registry. Inside tmux it addresses the active target; outside tmux it exits 2. Pass `--all` for the previous behavior.

### Features

* **agent:** persist the provider session ref on the Agent ([#625](https://github.com/crevissepartners/projmux/issues/625)) ([47d8cf5](https://github.com/crevissepartners/projmux/commit/47d8cf54a33609fb75d1be440756b8585da70b00))
* **agent:** rebind a resumed Agent to a new managed Pane ([#628](https://github.com/crevissepartners/projmux/issues/628)) ([6dfed76](https://github.com/crevissepartners/projmux/commit/6dfed762eed7e5941c289b43ca60d30ee1df7b50))
* **agent:** release the Agent when its managed Pane dies ([#631](https://github.com/crevissepartners/projmux/issues/631)) ([0256fc6](https://github.com/crevissepartners/projmux/commit/0256fc6ee2dfcb5be39849652bb5fd34f3e9fdee))
* **cli:** accept singular and plural kind spellings ([#640](https://github.com/crevissepartners/projmux/issues/640)) ([d8ed217](https://github.com/crevissepartners/projmux/commit/d8ed217a002f951ee1d43db9b69700b325f11b36))
* **cli:** add agent create composition ([#621](https://github.com/crevissepartners/projmux/issues/621)) ([b92947f](https://github.com/crevissepartners/projmux/commit/b92947f8b4836ce2a14d950aa44715a58ed61d88))
* **cli:** add agent namespace and lifecycle parity ([#616](https://github.com/crevissepartners/projmux/issues/616)) ([b600609](https://github.com/crevissepartners/projmux/commit/b60060933d225d5d565fd64e7afcba84fe5b552b))
* **cli:** add canonical compatibility replacements ([#664](https://github.com/crevissepartners/projmux/issues/664)) ([a54a21f](https://github.com/crevissepartners/projmux/commit/a54a21f9d21f871efde7d943ae040b7a6ede7147))
* **cli:** add detached materialization and window pane create ([#619](https://github.com/crevissepartners/projmux/issues/619)) ([edf6f75](https://github.com/crevissepartners/projmux/commit/edf6f75948ade683e33cd6c1b64ad89dbaeac4e4))
* **cli:** add detached runtime materialization and window/pane create ([edf6f75](https://github.com/crevissepartners/projmux/commit/edf6f75948ade683e33cd6c1b64ad89dbaeac4e4))
* **cli:** add public config render and apply spellings ([5a1cd8d](https://github.com/crevissepartners/projmux/commit/5a1cd8d72088fc3007695e88af1502b06825e22d))
* **cli:** add public verb-to-kind and runtime domain parity ([#615](https://github.com/crevissepartners/projmux/issues/615)) ([c33a1a5](https://github.com/crevissepartners/projmux/commit/c33a1a5caa0285bf82e58a7c01726c96887386c9))
* **cli:** contain destructive verbs to the active target ([#629](https://github.com/crevissepartners/projmux/issues/629)) ([cacd898](https://github.com/crevissepartners/projmux/commit/cacd8989960938a3b159758cb4c6bdb19cb307b7))
* **cli:** render list reads as aligned columns ([#637](https://github.com/crevissepartners/projmux/issues/637)) ([15599e3](https://github.com/crevissepartners/projmux/commit/15599e3f6b6ea9c32a68051a4b364e0f970c9d8d))
* **cli:** resolve the active target when no selector is given ([#626](https://github.com/crevissepartners/projmux/issues/626)) ([2b28c05](https://github.com/crevissepartners/projmux/commit/2b28c05a36e82d76aed6f4a4fcac336b33014bb4))
* **cli:** restore public config spelling and honest manifest ([#623](https://github.com/crevissepartners/projmux/issues/623)) ([5a1cd8d](https://github.com/crevissepartners/projmux/commit/5a1cd8d72088fc3007695e88af1502b06825e22d))
* **cli:** retire legacy compatibility routes ([#667](https://github.com/crevissepartners/projmux/issues/667)) ([a7147e7](https://github.com/crevissepartners/projmux/commit/a7147e7db9f7f2da60e87c680af585d239ec735f))
* **cli:** surface resource timestamps in read output ([#641](https://github.com/crevissepartners/projmux/issues/641)) ([8e009ba](https://github.com/crevissepartners/projmux/commit/8e009ba9492ac8ff3c789c99420b59d0f97a3575))
* **create:** rebalance panes after resource splits ([#654](https://github.com/crevissepartners/projmux/issues/654)) ([b6652b2](https://github.com/crevissepartners/projmux/commit/b6652b2ce280d7a2915470b9624ce15f4aebd349))
* **delete:** converge pane and agent live bindings ([#656](https://github.com/crevissepartners/projmux/issues/656)) ([85bf0ed](https://github.com/crevissepartners/projmux/commit/85bf0ed3b8ef23320d87871f722c05ebb8e19c65))
* **docs:** generate the cli reference from the command manifest ([#622](https://github.com/crevissepartners/projmux/issues/622)) ([199421f](https://github.com/crevissepartners/projmux/commit/199421f8220ea957468d0b9a7d195c337693518a))
* **get:** render plural reads as kubectl-style columns ([15599e3](https://github.com/crevissepartners/projmux/commit/15599e3f6b6ea9c32a68051a4b364e0f970c9d8d))
* **get:** show display names first in resource tables ([#660](https://github.com/crevissepartners/projmux/issues/660)) ([d9f97b9](https://github.com/crevissepartners/projmux/commit/d9f97b9b4d940ed3e7c4189495eabb7ce8d9d167))
* **hooks:** migrate managed ingest producers ([#658](https://github.com/crevissepartners/projmux/issues/658)) ([929a6bc](https://github.com/crevissepartners/projmux/commit/929a6bce8f22e5bb31c87e3c575e7eb68a675411))
* **keybindings:** support multi-stroke sequences ([#653](https://github.com/crevissepartners/projmux/issues/653)) ([e57d053](https://github.com/crevissepartners/projmux/commit/e57d0531363f7d702f9ea3a6754948d15cb146ee))
* **keybindings:** unify single and sequence recording ([#659](https://github.com/crevissepartners/projmux/issues/659)) ([39e57c6](https://github.com/crevissepartners/projmux/commit/39e57c6dc3b306bc3c48c8b5ea02a76e990145d2))
* **metadata:** add projmux resource metadata foundation ([#613](https://github.com/crevissepartners/projmux/issues/613)) ([4e94943](https://github.com/crevissepartners/projmux/commit/4e9494328cca2c6f09aa77008bd2ea4c58a50870))
* **notify:** remove desktop raise mode ([#610](https://github.com/crevissepartners/projmux/issues/610)) ([536803c](https://github.com/crevissepartners/projmux/commit/536803cee38e5eb7d8e4e93c6378aa378fa66505))
* **resources:** add explicit resource reconciliation ([#661](https://github.com/crevissepartners/projmux/issues/661)) ([2ea36fe](https://github.com/crevissepartners/projmux/commit/2ea36fe46571391fe157ffbd4c10dea3c6ff6f0c))
* **resources:** converge rename and rebind mirrors ([#665](https://github.com/crevissepartners/projmux/issues/665)) ([35f90b6](https://github.com/crevissepartners/projmux/commit/35f90b69915dec694560ff52f07749e54b5876e6))
* **selector:** add selector and read-only resolution ([#614](https://github.com/crevissepartners/projmux/issues/614)) ([6a44966](https://github.com/crevissepartners/projmux/commit/6a44966d0d279c96db9ed49906cc156235cf9c61))
* **selector:** scope reads to the active project ([#646](https://github.com/crevissepartners/projmux/issues/646)) ([db05225](https://github.com/crevissepartners/projmux/commit/db052250f2915a58941f063ea8508abff2879cb2))
* **settings:** add keybinding sequence authoring ([#655](https://github.com/crevissepartners/projmux/issues/655)) ([6a9fa53](https://github.com/crevissepartners/projmux/commit/6a9fa53308c9757f6cdbf63b01165e714734f910))
* **settings:** control row one statusbar segments ([#648](https://github.com/crevissepartners/projmux/issues/648)) ([7eda721](https://github.com/crevissepartners/projmux/commit/7eda721a98bb8ed55f980cc64fb8401919ba4b57))
* **settings:** control row zero HUD visibility ([#647](https://github.com/crevissepartners/projmux/issues/647)) ([23c7a80](https://github.com/crevissepartners/projmux/commit/23c7a808e5472ad1ea976c67c694a8e7f56e3343))
* **settings:** cut over to the target Settings navigation ([#632](https://github.com/crevissepartners/projmux/issues/632)) ([30faf7d](https://github.com/crevissepartners/projmux/commit/30faf7d9d35ae301acf281887a9fb866b30e3491))
* **settings:** make keybinding action results observable ([#636](https://github.com/crevissepartners/projmux/issues/636)) ([a2a8eca](https://github.com/crevissepartners/projmux/commit/a2a8ecadcb344e9acd4de48361580d4f3674ebcd))
* **settings:** retire project recipe and kube surfaces ([#649](https://github.com/crevissepartners/projmux/issues/649)) ([07e4dd7](https://github.com/crevissepartners/projmux/commit/07e4dd7a2799b0d11e48f90eb4a7fb1bf3d3bbac))
* **settings:** separate automation and notification ownership ([#633](https://github.com/crevissepartners/projmux/issues/633)) ([29ca1b4](https://github.com/crevissepartners/projmux/commit/29ca1b4515afdfdff574f5c991ab9ce9e19960c8))
* **settings:** version the keymap action-ID schema ([#643](https://github.com/crevissepartners/projmux/issues/643)) ([dd43a41](https://github.com/crevissepartners/projmux/commit/dd43a41a2b2c90ee374c9270181c3b358924222d))
* **usage:** control provider and window HUD visibility ([#650](https://github.com/crevissepartners/projmux/issues/650)) ([ae4ae3b](https://github.com/crevissepartners/projmux/commit/ae4ae3b3a3afab727e2c3446377f684003b86846))


### Bug Fixes

* **cli:** keep the agent owner leg in the pane table ([#638](https://github.com/crevissepartners/projmux/issues/638)) ([ceff307](https://github.com/crevissepartners/projmux/commit/ceff307787c9a1d098f5e495618c0dd07cc44463))
* **cli:** restore the AGENT leg to the panes table ([ceff307](https://github.com/crevissepartners/projmux/commit/ceff307787c9a1d098f5e495618c0dd07cc44463))
* **create:** avoid lifecycle hook reentrancy ([#651](https://github.com/crevissepartners/projmux/issues/651)) ([e0a84b2](https://github.com/crevissepartners/projmux/commit/e0a84b27c0b0338d2161e242547768812feeb466))
* **delete:** remove exact live window with resource ([#652](https://github.com/crevissepartners/projmux/issues/652)) ([a48168c](https://github.com/crevissepartners/projmux/commit/a48168c7cc17683376d51325f2f1450435b6aa21))
* **keybindings:** enforce reserved-key editor safety ([#657](https://github.com/crevissepartners/projmux/issues/657)) ([8ca5923](https://github.com/crevissepartners/projmux/commit/8ca5923bc0126a47575dce5848cd8a9b86a483f5))
* **registry:** converge managed runtime bindings ([#645](https://github.com/crevissepartners/projmux/issues/645)) ([8a9a860](https://github.com/crevissepartners/projmux/commit/8a9a860a11dbc5e0bf360f23f98417409735b01d))
* **registry:** derive Window and Pane status from live tmux ([#634](https://github.com/crevissepartners/projmux/issues/634)) ([7ff7ab1](https://github.com/crevissepartners/projmux/commit/7ff7ab1b8a40755c1498056409d1f4dffd67ce33))
* **registry:** import orphan live panes on reconcile ([#639](https://github.com/crevissepartners/projmux/issues/639)) ([600347d](https://github.com/crevissepartners/projmux/commit/600347dc2eb19f5ac92c1b1f7e39f28a2eb8f856))
* **registry:** link live agent panes to Agents and observe Agent status ([#642](https://github.com/crevissepartners/projmux/issues/642)) ([496ee9a](https://github.com/crevissepartners/projmux/commit/496ee9a502cda8e67bc8cf631143841c12fe0ee0))
* **registry:** reapply and adopt tmux bindings on reconcile ([46faf9c](https://github.com/crevissepartners/projmux/commit/46faf9c19383b31bc62d41a68e8c79363a03a113))
* **registry:** reapply pane and window bindings on reconcile ([#635](https://github.com/crevissepartners/projmux/issues/635)) ([46faf9c](https://github.com/crevissepartners/projmux/commit/46faf9c19383b31bc62d41a68e8c79363a03a113))
* **registry:** stop deriving Window names from runtime attributes ([#644](https://github.com/crevissepartners/projmux/issues/644)) ([bc1f9cc](https://github.com/crevissepartners/projmux/commit/bc1f9cce7d73a27ea6c50eae0e097fca82cbf001))
* **resources:** refresh pane liveness under registry lock ([#663](https://github.com/crevissepartners/projmux/issues/663)) ([4928b99](https://github.com/crevissepartners/projmux/commit/4928b99d8f7dad357195e954f2f3da60970ba357))
* **statusbar:** derive the usage width budget from the client ([#624](https://github.com/crevissepartners/projmux/issues/624)) ([cb4acd7](https://github.com/crevissepartners/projmux/commit/cb4acd741adc4315d3c4de9b924ff6d974987b76))
* **statusbar:** drop optional usage elements before official windows ([#630](https://github.com/crevissepartners/projmux/issues/630)) ([475f3ee](https://github.com/crevissepartners/projmux/commit/475f3eeb200657248d9479f59c314aaa4ce35c8c))
* **statusbar:** shed usage elements by priority instead of by tier ([475f3ee](https://github.com/crevissepartners/projmux/commit/475f3eeb200657248d9479f59c314aaa4ce35c8c))
* **statusbar:** stop reserving the notify budget from the usage width ([#627](https://github.com/crevissepartners/projmux/issues/627)) ([7e84583](https://github.com/crevissepartners/projmux/commit/7e845832b5fa41f2928c9bd161acb20e895f32ea))
* **usage:** make collection failures visible ([#618](https://github.com/crevissepartners/projmux/issues/618)) ([98ec3b1](https://github.com/crevissepartners/projmux/commit/98ec3b1df1177a5b0c83691ca00bcb1cf097c2c9))
* **usage:** show staleness at the statusbar width ([#620](https://github.com/crevissepartners/projmux/issues/620)) ([c43f7f1](https://github.com/crevissepartners/projmux/commit/c43f7f12232e94f902a9286c1b4cfd950864b729))

## [0.10.1](https://github.com/crevissepartners/projmux/compare/v0.10.0...v0.10.1) (2026-08-14)


### Features

* add session state operational outcomes ([09582bd](https://github.com/crevissepartners/projmux/commit/09582bdb2f3501c0f65bb291467e55117a9c98e5))
* **diagnostics:** add AI watcher and ingest transitions ([#603](https://github.com/crevissepartners/projmux/issues/603)) ([d6ee8af](https://github.com/crevissepartners/projmux/commit/d6ee8af45e4bbd9f83e4fac1efb7efb564ed272d))
* **diagnostics:** add notify and focus transitions ([#602](https://github.com/crevissepartners/projmux/issues/602)) ([3056eb8](https://github.com/crevissepartners/projmux/commit/3056eb8e921c7447a7dfeb66e4f404d440a71d5d))
* **diagnostics:** add resource sampler anomaly outcomes ([#604](https://github.com/crevissepartners/projmux/issues/604)) ([f00083a](https://github.com/crevissepartners/projmux/commit/f00083a4403ef672be1959cf58be1d13fa90406a))
* **diagnostics:** add session state operational outcomes ([#597](https://github.com/crevissepartners/projmux/issues/597)) ([09582bd](https://github.com/crevissepartners/projmux/commit/09582bdb2f3501c0f65bb291467e55117a9c98e5))
* **hooks:** wire lifecycle hook context ([#598](https://github.com/crevissepartners/projmux/issues/598)) ([0bc4219](https://github.com/crevissepartners/projmux/commit/0bc421997a416e5a91d6a22218d5f9d19cc17d59))


### Bug Fixes

* **config:** preserve symlinks during atomic writes ([#601](https://github.com/crevissepartners/projmux/issues/601)) ([8ba2fd8](https://github.com/crevissepartners/projmux/commit/8ba2fd8c11d30a8e216d42c6bada324574eaf8ac))
* **security:** bump Go toolchain to 1.26.6 ([#599](https://github.com/crevissepartners/projmux/issues/599)) ([0581712](https://github.com/crevissepartners/projmux/commit/058171267587eba0fc9d4017cada0c63fdc9dba0))
* **ui:** align installed surface feedback and localization ([#607](https://github.com/crevissepartners/projmux/issues/607)) ([3c55911](https://github.com/crevissepartners/projmux/commit/3c559110c1dea064ef6ddacc6c5d54556caa0862))
* **ui:** keep sessions footer visible at 80 columns ([#608](https://github.com/crevissepartners/projmux/issues/608)) ([be065de](https://github.com/crevissepartners/projmux/commit/be065def6e31009d7c508a7962702eba03ec40d8))

## [0.10.0](https://github.com/crevissepartners/projmux/compare/v0.9.0...v0.10.0) (2026-08-12)


### ⚠ BREAKING CHANGES

* **doctor:** make diagnostics strictly read-only ([#590](https://github.com/crevissepartners/projmux/issues/590))
* **terminal:** projmux init and its legacy --dry-run flag are removed; use projmux setup terminal instead.
* **keybindings:** retire pane topic rename alias ([#585](https://github.com/crevissepartners/projmux/issues/585))
* **picker:** remove retired fzf compatibility surface ([#581](https://github.com/crevissepartners/projmux/issues/581))

### Features

* **diagnostics:** add redacted support reports ([#593](https://github.com/crevissepartners/projmux/issues/593)) ([51ac8b4](https://github.com/crevissepartners/projmux/commit/51ac8b4c4abbd2439768fd7033ebe944b7262517))
* **diagnostics:** adopt runtime lifecycle events ([#594](https://github.com/crevissepartners/projmux/issues/594)) ([900eaeb](https://github.com/crevissepartners/projmux/commit/900eaeb7ceb4c044dd780d73489eeb622854848e))
* **doctor:** add runtime health diagnostics ([#596](https://github.com/crevissepartners/projmux/issues/596)) ([6a98459](https://github.com/crevissepartners/projmux/commit/6a984593b167a57d54ca52847e7ed7b265e16ec5))
* **doctor:** make diagnostics read-only and versioned ([5d3a864](https://github.com/crevissepartners/projmux/commit/5d3a8644e0aa8a13d5d44ef03aa8a6c6d10e7bd2))
* **doctor:** make diagnostics strictly read-only ([#590](https://github.com/crevissepartners/projmux/issues/590)) ([5d3a864](https://github.com/crevissepartners/projmux/commit/5d3a8644e0aa8a13d5d44ef03aa8a6c6d10e7bd2))
* **resources:** improve inspector hierarchy and layout ([#582](https://github.com/crevissepartners/projmux/issues/582)) ([d4c3bd0](https://github.com/crevissepartners/projmux/commit/d4c3bd00ad390f0a8721be5fb8e7b00d88472406))
* **resources:** polish inspector live states ([#584](https://github.com/crevissepartners/projmux/issues/584)) ([41de6e1](https://github.com/crevissepartners/projmux/commit/41de6e1bb4ac6b546ce6c5154f31b9fdb7dc7389))
* **resources:** refine pane hierarchy UX ([#591](https://github.com/crevissepartners/projmux/issues/591)) ([f4e64eb](https://github.com/crevissepartners/projmux/commit/f4e64eb0785fe4efab0bbd2c782304455417ccdc))
* **usage:** preserve Claude named quota details ([#586](https://github.com/crevissepartners/projmux/issues/586)) ([837004f](https://github.com/crevissepartners/projmux/commit/837004f737e0fe086a12867c60f4bfe0e628b53d))


### Bug Fixes

* **diagnostics:** complete lifecycle adoption ([#595](https://github.com/crevissepartners/projmux/issues/595)) ([85abf59](https://github.com/crevissepartners/projmux/commit/85abf596d20d65ea22346f384afe49c506f1c907))
* **resources:** resolve missing project anchors from pane paths ([#588](https://github.com/crevissepartners/projmux/issues/588)) ([90007b0](https://github.com/crevissepartners/projmux/commit/90007b0a73f90ab4f4a3aa219142e7c91f664baa))
* retire stale C-t pane label binding ([c7708c9](https://github.com/crevissepartners/projmux/commit/c7708c95456c14c8ac236dadafe8bb989129eff4))
* **statusbar:** polish usage popup column budgets ([#587](https://github.com/crevissepartners/projmux/issues/587)) ([85f5a6e](https://github.com/crevissepartners/projmux/commit/85f5a6eaa6c54571f379ffc30de08044e503624b))
* **tmux:** retire stale C-t pane label binding ([#592](https://github.com/crevissepartners/projmux/issues/592)) ([c7708c9](https://github.com/crevissepartners/projmux/commit/c7708c95456c14c8ac236dadafe8bb989129eff4))
* **usage:** project official status windows ([#583](https://github.com/crevissepartners/projmux/issues/583)) ([37133c3](https://github.com/crevissepartners/projmux/commit/37133c33f8896da719a1cee8e21f94ce4ca28019))


### Performance Improvements

* **ci:** cache pinned security tools ([#579](https://github.com/crevissepartners/projmux/issues/579)) ([ee04b26](https://github.com/crevissepartners/projmux/commit/ee04b26b8a72ea2bae33b52d41d9fe8d24f0f807))


### Code Refactoring

* **keybindings:** retire pane topic rename alias ([#585](https://github.com/crevissepartners/projmux/issues/585)) ([8f90d61](https://github.com/crevissepartners/projmux/commit/8f90d6143b5b677e05dbe098dbc776c24e5bb454))
* **picker:** remove retired fzf compatibility surface ([#581](https://github.com/crevissepartners/projmux/issues/581)) ([f82e46e](https://github.com/crevissepartners/projmux/commit/f82e46ed146f209491c0a8d8dd4bb808827b4141))
* **terminal:** remove deprecated init command ([#589](https://github.com/crevissepartners/projmux/issues/589)) ([6dcf995](https://github.com/crevissepartners/projmux/commit/6dcf99522c884bfe509997bf9b04cb102e0f4562))

## [0.9.0](https://github.com/crevissepartners/projmux/compare/v0.8.4...v0.9.0) (2026-08-12)


### ⚠ BREAKING CHANGES

* remove psmux support ([#578](https://github.com/crevissepartners/projmux/issues/578))
* **settings:** remove the standalone notification queue and hook override Settings rows and stale Labs picker/keybindings exposure.

### Features

* add pane label identity slice ([#563](https://github.com/crevissepartners/projmux/issues/563)) ([995ee4d](https://github.com/crevissepartners/projmux/commit/995ee4dca5488ece478b680a1c41b31aee1080df))
* **ai:** discover Antigravity current storage resumes ([#573](https://github.com/crevissepartners/projmux/issues/573)) ([f550f9a](https://github.com/crevissepartners/projmux/commit/f550f9a1f966eb8f23c66ff8d9326545f408bddf))
* **ai:** integrate Antigravity statusline attention ([#571](https://github.com/crevissepartners/projmux/issues/571)) ([cca0070](https://github.com/crevissepartners/projmux/commit/cca0070dfff0341d13e23948be65bdc9e95c1e06))
* **ai:** manage Antigravity hooks integration ([#570](https://github.com/crevissepartners/projmux/issues/570)) ([60e1dba](https://github.com/crevissepartners/projmux/commit/60e1dbac4b3412fbf0a190e0619a589217302bee))
* **ai:** print direct split pane IDs ([#560](https://github.com/crevissepartners/projmux/issues/560)) ([24683f6](https://github.com/crevissepartners/projmux/commit/24683f63d39861421a418ae74b6ca72511fbaca2))
* **ai:** surface Antigravity quota buckets ([#572](https://github.com/crevissepartners/projmux/issues/572)) ([073d426](https://github.com/crevissepartners/projmux/commit/073d426ccf6776a063b2f493cc44b1c40b22777e))
* **diagnostics:** add local operational event foundation ([#576](https://github.com/crevissepartners/projmux/issues/576)) ([b004a33](https://github.com/crevissepartners/projmux/commit/b004a3394502ab09d47abb6008c85d01adf2d59f))
* **doctor:** deprecate mutation flags ([#567](https://github.com/crevissepartners/projmux/issues/567)) ([9377085](https://github.com/crevissepartners/projmux/commit/937708539925cc1c9eaffce3b41d0c09305badee))
* manage Antigravity hooks integration ([60e1dba](https://github.com/crevissepartners/projmux/commit/60e1dbac4b3412fbf0a190e0619a589217302bee))
* remove psmux support ([#578](https://github.com/crevissepartners/projmux/issues/578)) ([60e4ca0](https://github.com/crevissepartners/projmux/commit/60e4ca0c899d1b3ab75bca04e072aa8f19f9e7de))
* **resources:** add interactive resource inspector ([#575](https://github.com/crevissepartners/projmux/issues/575)) ([b9a1ae8](https://github.com/crevissepartners/projmux/commit/b9a1ae86839e81c5e55527509317f2943d9b506b))
* **resources:** add Linux attribution core ([#574](https://github.com/crevissepartners/projmux/issues/574)) ([1eeb633](https://github.com/crevissepartners/projmux/commit/1eeb633d2cd37e8fc23941df533504d53306c58c))
* **sessionstate:** restore pane identity metadata ([#564](https://github.com/crevissepartners/projmux/issues/564)) ([eaae8d0](https://github.com/crevissepartners/projmux/commit/eaae8d0c6e3d06bfecc13292573972c7f3855f72))
* **settings:** streamline guidance and action feedback ([#568](https://github.com/crevissepartners/projmux/issues/568)) ([726960a](https://github.com/crevissepartners/projmux/commit/726960a168a3216dd3754735b7c6ad2ca06d138f))
* **setup:** add terminal remediation subcommand ([#566](https://github.com/crevissepartners/projmux/issues/566)) ([bc5607f](https://github.com/crevissepartners/projmux/commit/bc5607ff4ea903896ad518d05bcb24999357e4b4))
* **statusbar:** add live resource severity styles ([#565](https://github.com/crevissepartners/projmux/issues/565)) ([9a22411](https://github.com/crevissepartners/projmux/commit/9a224115b5082ca19f6f245f999fa195546dc269))


### Bug Fixes

* **ai:** align Antigravity v1.1.12 hook contract ([#569](https://github.com/crevissepartners/projmux/issues/569)) ([6600590](https://github.com/crevissepartners/projmux/commit/660059081d86e3e5782d63e1347b02bb8f18cf21))
* **diagnostics:** exclude automatic success outcomes ([#577](https://github.com/crevissepartners/projmux/issues/577)) ([5066b41](https://github.com/crevissepartners/projmux/commit/5066b41c6c6226c063e45eee4df559b4603f3071))
* **settings:** remove stale settings actions ([#562](https://github.com/crevissepartners/projmux/issues/562)) ([38f8037](https://github.com/crevissepartners/projmux/commit/38f80373faeddd21eb107afd983c9367064f8547))

## [0.8.4](https://github.com/crevissepartners/projmux/compare/v0.8.3...v0.8.4) (2026-08-11)


### Features

* support live resources on macOS ([#558](https://github.com/crevissepartners/projmux/issues/558)) ([5ff7a1c](https://github.com/crevissepartners/projmux/commit/5ff7a1cdaa29c009ecb83c632c7e9c23fefcccfc))

## [0.8.3](https://github.com/crevissepartners/projmux/compare/v0.8.2...v0.8.3) (2026-08-11)


### Bug Fixes

* refresh macOS key broker after accessibility approval ([#555](https://github.com/crevissepartners/projmux/issues/555)) ([fcb854b](https://github.com/crevissepartners/projmux/commit/fcb854b416dd458a1c6663b3beb9f1b19f31d347))
* stabilize macOS add key capture ([#557](https://github.com/crevissepartners/projmux/issues/557)) ([33cd644](https://github.com/crevissepartners/projmux/commit/33cd64457c2b893fd4ac63592817d841cceb9d2c))

## [0.8.2](https://github.com/crevissepartners/projmux/compare/v0.8.1...v0.8.2) (2026-08-10)


### Features

* add Linux resource statusbar lab ([3a5661a](https://github.com/crevissepartners/projmux/commit/3a5661aebe85ca29af48ba84b5dbbc16f22d520d))
* **tmux:** add Linux resource statusbar Lab ([#554](https://github.com/crevissepartners/projmux/issues/554)) ([3a5661a](https://github.com/crevissepartners/projmux/commit/3a5661aebe85ca29af48ba84b5dbbc16f22d520d))


### Bug Fixes

* **npm:** preserve native macOS key adapter ([#551](https://github.com/crevissepartners/projmux/issues/551)) ([5be5d7c](https://github.com/crevissepartners/projmux/commit/5be5d7c99ed0a4f12df42eadee9b6b3e98b75b89))
* **tmux:** canonicalize executable path across npm update renames ([#553](https://github.com/crevissepartners/projmux/issues/553)) ([7544c43](https://github.com/crevissepartners/projmux/commit/7544c436e6fadb9f5b0fcbb18cee5c5f6474a2f5))

## [0.8.1](https://github.com/crevissepartners/projmux/compare/v0.8.0...v0.8.1) (2026-08-09)


### Bug Fixes

* **keybindings:** add staged key recorder ([#550](https://github.com/crevissepartners/projmux/issues/550)) ([a5d67ca](https://github.com/crevissepartners/projmux/commit/a5d67ca3f9ad2c71475407f6979a03a761e95316))
* **keybindings:** allow typing in Add-key key-name entry ([#549](https://github.com/crevissepartners/projmux/issues/549)) ([34fb5fb](https://github.com/crevissepartners/projmux/commit/34fb5fbf0ee9d9ee749184bcd671a9f69d34c9d3))
* **keybindings:** route Add key to typed entry when physical capture unavailable ([#547](https://github.com/crevissepartners/projmux/issues/547)) ([5820a9f](https://github.com/crevissepartners/projmux/commit/5820a9f9803ac182022937e4705101385cf3dda3))

## [0.8.0](https://github.com/crevissepartners/projmux/compare/v0.7.6...v0.8.0) (2026-08-04)


### ⚠ BREAKING CHANGES

* removes the [insert_file_text.<name>] config surface, InsertFileText action, and insert-file-text CLI command.

### Features

* add native macOS keybinding opt-out ([cebe16a](https://github.com/crevissepartners/projmux/commit/cebe16a60dacc831d8e188d287ec793377bb843c))
* **macos:** add native keybinding opt-out ([#533](https://github.com/crevissepartners/projmux/issues/533)) ([cebe16a](https://github.com/crevissepartners/projmux/commit/cebe16a60dacc831d8e188d287ec793377bb843c))
* remove InsertFileText generic pane insert ([#541](https://github.com/crevissepartners/projmux/issues/541)) ([81026e3](https://github.com/crevissepartners/projmux/commit/81026e387ce99508e07b07cc8d6b7df1c835bca2))
* **theme:** add daylight fully-light builtin preset (bright preset Phase 1) ([#546](https://github.com/crevissepartners/projmux/issues/546)) ([3ae916c](https://github.com/crevissepartners/projmux/commit/3ae916cea6028fdcbf9269b08228c44f8773cab7))
* **theme:** add daylight fully-light builtin preset (roadmap Phase 1) ([3ae916c](https://github.com/crevissepartners/projmux/commit/3ae916cea6028fdcbf9269b08228c44f8773cab7))
* **tmux:** add right-click pane context menu with AI Resume Picker ([#543](https://github.com/crevissepartners/projmux/issues/543)) ([425d5d0](https://github.com/crevissepartners/projmux/commit/425d5d071ace0b4df3e022172904971e2e0a7cab))
* **usage:** add throttled HUD refresh key (Phase 0) ([#528](https://github.com/crevissepartners/projmux/issues/528)) ([dcfe133](https://github.com/crevissepartners/projmux/commit/dcfe1336fbc98c1fca7ddba89f391c1caaa9954d))


### Bug Fixes

* **aisessions:** filter Claude resume-picker noise tags (Phase 0) ([#527](https://github.com/crevissepartners/projmux/issues/527)) ([b4f866b](https://github.com/crevissepartners/projmux/commit/b4f866b33cff3eb638cedee4123946f6dd36a843))
* bound status and picker git commands ([7f7347b](https://github.com/crevissepartners/projmux/commit/7f7347bab0d21fea795eeca7180d5b813fa4a207))
* clean stale state artifacts ([#542](https://github.com/crevissepartners/projmux/issues/542)) ([497eab4](https://github.com/crevissepartners/projmux/commit/497eab448d9e67c32ce95344b8fe38aeadbf0945))
* **core:** serialize store lock jitter RNG ([#537](https://github.com/crevissepartners/projmux/issues/537)) ([b70555a](https://github.com/crevissepartners/projmux/commit/b70555a12993dc80fe96c08628aaad8e31a4d6a5))
* filter Claude resume noise tags ([b4f866b](https://github.com/crevissepartners/projmux/commit/b4f866b33cff3eb638cedee4123946f6dd36a843))
* **notify:** bound queue during reconcile ([#539](https://github.com/crevissepartners/projmux/issues/539)) ([2927ec0](https://github.com/crevissepartners/projmux/commit/2927ec0d09c522736e3d4b0e0f426daf229f1dbc))
* **picker:** stop interactive input reader leaks ([#536](https://github.com/crevissepartners/projmux/issues/536)) ([edd59e9](https://github.com/crevissepartners/projmux/commit/edd59e9712ea0939a063e7607a72dc003be28aca))
* **security:** gate project layout commands by content hash ([a4927b8](https://github.com/crevissepartners/projmux/commit/a4927b84af6f1aad232cc7b41bb6dd078a80fca2))
* **security:** gate project layout commands by content hash (trust boundary) ([#529](https://github.com/crevissepartners/projmux/issues/529)) ([a4927b8](https://github.com/crevissepartners/projmux/commit/a4927b84af6f1aad232cc7b41bb6dd078a80fca2))
* **security:** harden release updater boundaries ([#532](https://github.com/crevissepartners/projmux/issues/532)) ([18cddbe](https://github.com/crevissepartners/projmux/commit/18cddbef0e1440a4639f10d3c3f8d39479cf05bb))
* **security:** harden sensitive local state permissions ([#535](https://github.com/crevissepartners/projmux/issues/535)) ([2173c74](https://github.com/crevissepartners/projmux/commit/2173c741ac9d8731f5e424f74e7fca87bf033a0e))
* **security:** pin Go toolchain to go1.26.5 for stdlib vuln patches ([#525](https://github.com/crevissepartners/projmux/issues/525)) ([715a0e3](https://github.com/crevissepartners/projmux/commit/715a0e31d0784108850a4d86beff5657d73be116))
* **status:** bound status/picker git commands with timeouts (Phase 0) ([#534](https://github.com/crevissepartners/projmux/issues/534)) ([7f7347b](https://github.com/crevissepartners/projmux/commit/7f7347bab0d21fea795eeca7180d5b813fa4a207))
* **theme:** light-background contrast corrections for statusbar/notify/trust surfaces (bright preset phase 2) ([#545](https://github.com/crevissepartners/projmux/issues/545)) ([f97de18](https://github.com/crevissepartners/projmux/commit/f97de18ada2aeb643885498bb126c93b9cced886))
* **tmux:** open pane menu resume picker via popup-toggle entrypoint ([#544](https://github.com/crevissepartners/projmux/issues/544)) ([fa3da53](https://github.com/crevissepartners/projmux/commit/fa3da53be7fe43fa9e5b7d4564a4377855a66d8a))

## [0.7.6](https://github.com/crevissepartners/projmux/compare/v0.7.5...v0.7.6) (2026-07-28)


### Features

* **keybindings:** add native Darwin key transport ([#523](https://github.com/crevissepartners/projmux/issues/523)) ([57a07c8](https://github.com/crevissepartners/projmux/commit/57a07c8d6dd29aa031ed478a013006cb1ab9503c))

## [0.7.5](https://github.com/crevissepartners/projmux/compare/v0.7.4...v0.7.5) (2026-07-27)


### Bug Fixes

* **aisessions:** unwrap codex XML context from resume titles ([005131c](https://github.com/crevissepartners/projmux/commit/005131ca9766ecb90eed3eedefef1e43618ce646))
* **aisessions:** unwrap codex XML context from resume titles (Phase 0) ([#520](https://github.com/crevissepartners/projmux/issues/520)) ([005131c](https://github.com/crevissepartners/projmux/commit/005131ca9766ecb90eed3eedefef1e43618ce646))
* classify Codex usage windows semantically ([e29263f](https://github.com/crevissepartners/projmux/commit/e29263fb7a50771f72172b36c7acee8673ab9d15))
* **usage:** classify Codex rate-limit windows by window_minutes (Phase 0) ([#522](https://github.com/crevissepartners/projmux/issues/522)) ([e29263f](https://github.com/crevissepartners/projmux/commit/e29263fb7a50771f72172b36c7acee8673ab9d15))

## [0.7.4](https://github.com/crevissepartners/projmux/compare/v0.7.3...v0.7.4) (2026-07-23)


### Features

* **keybindings:** move AI split picker to Alt-7 ([#514](https://github.com/crevissepartners/projmux/issues/514)) ([6a28b83](https://github.com/crevissepartners/projmux/commit/6a28b83d8b25384117719710e759dcd8e891ded7))


### Bug Fixes

* **attention:** skip focus-hook attention arm/clear during sidebar preview (Phase 1) ([cd28209](https://github.com/crevissepartners/projmux/commit/cd282099f0139dacf69fb43db986a8c4863908f4))
* **attention:** suppress sidebar-preview attention arm/clear churn (Phase 1) ([#519](https://github.com/crevissepartners/projmux/issues/519)) ([cd28209](https://github.com/crevissepartners/projmux/commit/cd282099f0139dacf69fb43db986a8c4863908f4))
* **sidebar:** make live switch a side-effect-free preview for recent-windows ([9af6dcb](https://github.com/crevissepartners/projmux/commit/9af6dcbec5a338cb0ffbd38b03d67c0f809c5119))
* **sidebar:** sidebar live switch = preview, recent record on commit only (Phase 0) ([#518](https://github.com/crevissepartners/projmux/issues/518)) ([9af6dcb](https://github.com/crevissepartners/projmux/commit/9af6dcbec5a338cb0ffbd38b03d67c0f809c5119))
* **switch:** dedup symlinked projects via canonical real-path identity ([#501](https://github.com/crevissepartners/projmux/issues/501)) ([0221702](https://github.com/crevissepartners/projmux/commit/02217027597edc6bfac28d1275561e159d245603))
* **switch:** rebuild symlinked current-path candidate in alias form ([#503](https://github.com/crevissepartners/projmux/issues/503)) ([05a2537](https://github.com/crevissepartners/projmux/commit/05a253712caa3818dceed30a7bea2f3d48ec9e6a))

## [0.7.3](https://github.com/crevissepartners/projmux/compare/v0.7.2...v0.7.3) (2026-07-07)


### Features

* **notify:** clear gone notifications via G key ([#499](https://github.com/crevissepartners/projmux/issues/499)) ([99e4f66](https://github.com/crevissepartners/projmux/commit/99e4f662a088d28d4d5a533ff8798c107931487b))


### Bug Fixes

* **notify:** rebind clear-gone to lowercase g ([#500](https://github.com/crevissepartners/projmux/issues/500)) ([907fcde](https://github.com/crevissepartners/projmux/commit/907fcde581dd5d57866d8414c1a5b18c6a0adbd6))
* **recent-windows:** de-slug project badge via shared display-name wrapper ([#498](https://github.com/crevissepartners/projmux/issues/498)) ([91f94cd](https://github.com/crevissepartners/projmux/commit/91f94cdb9b00e8aad28a31cadb89b89f4b4b818e))
* **recent-windows:** session over drifted cwd for anchor-less badge ([#493](https://github.com/crevissepartners/projmux/issues/493)) ([726a2c2](https://github.com/crevissepartners/projmux/commit/726a2c2fb58c8a6c27e09b0f451ee767d4fd7e70))
* **update:** npm install -g [@latest](https://github.com/latest) + installer autodetect + surfaced feedback ([#495](https://github.com/crevissepartners/projmux/issues/495)) ([34c7d3e](https://github.com/crevissepartners/projmux/commit/34c7d3eee3cf858d0cfcdfe7fe85d6617bcb13fb))
* **update:** npm install -g [@latest](https://github.com/latest), installer autodetect, surfaced feedback ([34c7d3e](https://github.com/crevissepartners/projmux/commit/34c7d3eee3cf858d0cfcdfe7fe85d6617bcb13fb))

## [0.7.2](https://github.com/crevissepartners/projmux/compare/v0.7.1...v0.7.2) (2026-07-01)


### Features

* **ai:** antigravity resume discovery from history.jsonl (Phase 2) ([43acdbf](https://github.com/crevissepartners/projmux/commit/43acdbfabcc22b95a5ba46bd7d6839d36a0f081e))
* **ai:** antigravity session inclusion in resume picker — disk discovery (Phase 2) ([#487](https://github.com/crevissepartners/projmux/issues/487)) ([43acdbf](https://github.com/crevissepartners/projmux/commit/43acdbfabcc22b95a5ba46bd7d6839d36a0f081e))
* **ai:** antigravity usage parity — context-window HUD/status exposure (Phase 0) ([#486](https://github.com/crevissepartners/projmux/issues/486)) ([fb8822c](https://github.com/crevissepartners/projmux/commit/fb8822c87fc64ec3dee4ac2265ef2d9e9deb2f90))
* **ai:** configurable resume picker limit (Phase 1) ([#480](https://github.com/crevissepartners/projmux/issues/480)) ([ca47811](https://github.com/crevissepartners/projmux/commit/ca47811a8c3761a255b22954859170dddc39e9aa))
* **ai:** cwd-depth scope for resume picker (Phase 2) ([#481](https://github.com/crevissepartners/projmux/issues/481)) ([125dfc5](https://github.com/crevissepartners/projmux/commit/125dfc51da193906f4a8dead300b2a255ffa9e67))
* **ai:** drill-in IA for resume picker settings (Phase 3) ([#482](https://github.com/crevissepartners/projmux/issues/482)) ([5f88b86](https://github.com/crevissepartners/projmux/commit/5f88b86516b2290143874097e6a3d015ffbd9630))
* **ai:** fixed-column resume picker row view (Phase 0) ([#479](https://github.com/crevissepartners/projmux/issues/479)) ([3ffcd3e](https://github.com/crevissepartners/projmux/commit/3ffcd3e17003bf0a2151929b5adcb94eb2f5eae1))
* **ai:** recency-anchored resume row with per-agent badge + turn count (Phase 0) ([#485](https://github.com/crevissepartners/projmux/issues/485)) ([3ac6e8a](https://github.com/crevissepartners/projmux/commit/3ac6e8a34135d47d9227067f6a88ff0893d6b47b))
* **ai:** resume session split picker ([#476](https://github.com/crevissepartners/projmux/issues/476)) ([44edb99](https://github.com/crevissepartners/projmux/commit/44edb993fc6f4dc89e684f74316f1eacf867df81))
* **ai:** session-anchored cwd for AI split/resume (Phase 1) ([#488](https://github.com/crevissepartners/projmux/issues/488)) ([2167fb8](https://github.com/crevissepartners/projmux/commit/2167fb8d8ca0e2bdceac88530adb5480a4c54366))
* **ai:** symlink loop guard + session uniqueness for resume discovery (Phase 4) ([#483](https://github.com/crevissepartners/projmux/issues/483)) ([92b8241](https://github.com/crevissepartners/projmux/commit/92b82417e24683ef489be8830437f2ddeef279e1))


### Bug Fixes

* **ai:** accurate resume turn count via full-file deferred scan ([#490](https://github.com/crevissepartners/projmux/issues/490) follow-up) ([#492](https://github.com/crevissepartners/projmux/issues/492)) ([541b0a7](https://github.com/crevissepartners/projmux/commit/541b0a775f8dc5846acaf8d04ff9561b865b9d91))
* **ai:** count resume turns over the whole log, not the 100-line window ([541b0a7](https://github.com/crevissepartners/projmux/commit/541b0a775f8dc5846acaf8d04ff9561b865b9d91))
* close notify sidebar after child enter ([#475](https://github.com/crevissepartners/projmux/issues/475)) ([17330ad](https://github.com/crevissepartners/projmux/commit/17330ad4aac5cc61598be4d15f84078dcccec7ad))
* keep notify sidebar open after child enter ([#473](https://github.com/crevissepartners/projmux/issues/473)) ([765f949](https://github.com/crevissepartners/projmux/commit/765f94981f6266081a77ab6d0266693e55c9aaaa))
* **recent-windows:** project badge = session-anchor basename ([#489](https://github.com/crevissepartners/projmux/issues/489)) ([67c30c1](https://github.com/crevissepartners/projmux/commit/67c30c196ebc18af4f7e00b18af0c046a6f527ba))
* **recent-windows:** resolve worktree cwd to main repo project badge ([6eb64e9](https://github.com/crevissepartners/projmux/commit/6eb64e9deea27690a34df119435548e8ac6222f1))
* **recent-windows:** worktree cwd resolves to main repo project badge ([#489](https://github.com/crevissepartners/projmux/issues/489) follow-up) ([#491](https://github.com/crevissepartners/projmux/issues/491)) ([6eb64e9](https://github.com/crevissepartners/projmux/commit/6eb64e9deea27690a34df119435548e8ac6222f1))
* **sidebar:** follow active session cursor after Ctrl-X kill ([#484](https://github.com/crevissepartners/projmux/issues/484)) ([3b270eb](https://github.com/crevissepartners/projmux/commit/3b270ebf1d46d43ee5481ef106f12a5b08ce322e))


### Performance Improvements

* **ai:** defer resume turn count so discovery renders fast again ([#490](https://github.com/crevissepartners/projmux/issues/490)) ([357a2ef](https://github.com/crevissepartners/projmux/commit/357a2efad166b65edee507b35efd8b1fb21d14d3))
* **ai:** limit resume discovery to recent sessions ([#478](https://github.com/crevissepartners/projmux/issues/478)) ([703a1dd](https://github.com/crevissepartners/projmux/commit/703a1ddfc82476d97710bf1fdf9a7c9b0fe14184))
* **ai:** speed up resume session discovery ([#477](https://github.com/crevissepartners/projmux/issues/477)) ([9fc6687](https://github.com/crevissepartners/projmux/commit/9fc66876a87ee7b86584f2430576510be89abbf6))

## [0.7.1](https://github.com/crevissepartners/projmux/compare/v0.7.0...v0.7.1) (2026-06-21)


### Features

* add keybinding delivery diagnostics ([#440](https://github.com/crevissepartners/projmux/issues/440)) ([b601433](https://github.com/crevissepartners/projmux/commit/b6014334d62ca43225dcb4f40a14bc019bcc6370))
* **i18n:** complete localization coverage for pickers and project settings ([#455](https://github.com/crevissepartners/projmux/issues/455)) ([dc2a8c1](https://github.com/crevissepartners/projmux/commit/dc2a8c10885dfa3a634c5a96ba687a2a393ad91c))
* **theme:** 256-color grid picker with live preview (P4) ([#462](https://github.com/crevissepartners/projmux/issues/462)) ([8e90270](https://github.com/crevissepartners/projmux/commit/8e902702ca3bb34291f2445def37ae5c47d397dc))
* **theme:** active pane & popup chrome correction (Phase 5.5) ([#449](https://github.com/crevissepartners/projmux/issues/449)) ([06eb530](https://github.com/crevissepartners/projmux/commit/06eb5307c3cb4f1ab7106d6f6862180335dcb6aa))
* **theme:** add inspired preset pairs ([#465](https://github.com/crevissepartners/projmux/issues/465)) ([bf39737](https://github.com/crevissepartners/projmux/commit/bf3973743e0a0bb6878c7da38cd2d137f5f58035))
* **theme:** add terminal and fixed background presets ([#464](https://github.com/crevissepartners/projmux/issues/464)) ([ea0ff8a](https://github.com/crevissepartners/projmux/commit/ea0ff8abfc89e3e6500e48e53aa4a78ad93032f3))
* **theme:** add terminal-native preset using default backgrounds (P2) ([#460](https://github.com/crevissepartners/projmux/issues/460)) ([d192b0e](https://github.com/crevissepartners/projmux/commit/d192b0e746bc32dc8943a2d5ff0ea241bbff013c))
* **theme:** close theme apply-path gaps and add terminal-default option ([#454](https://github.com/crevissepartners/projmux/issues/454)) ([20dac90](https://github.com/crevissepartners/projmux/commit/20dac90ee9c8163018e59378e9dce791e0d360e0))
* **theme:** group theme editor tokens by priority (P3) ([#461](https://github.com/crevissepartners/projmux/issues/461)) ([2d1e914](https://github.com/crevissepartners/projmux/commit/2d1e91420469a869d91c67586006e1d6236f1fcc))
* **theme:** migrate state/severity + AI status cluster to role map (Phase 3) ([1dc6fd8](https://github.com/crevissepartners/projmux/commit/1dc6fd8a7ce8d5aeac0ddf3ffde00dba2d827495))
* **theme:** native UI semantic consolidation (Phase 5) ([#448](https://github.com/crevissepartners/projmux/issues/448)) ([8caf8b3](https://github.com/crevissepartners/projmux/commit/8caf8b36105b543b6cbaa5e92e476200baa9158f))
* **theme:** pane vs popup background separation (Phase 6b) ([#451](https://github.com/crevissepartners/projmux/issues/451)) ([1d6926a](https://github.com/crevissepartners/projmux/commit/1d6926a91ce12c4e04afab8b2c951f0b4ced85b6))
* **theme:** preset design rubric + fix midnight state-color collision (P1) ([#459](https://github.com/crevissepartners/projmux/issues/459)) ([e974e46](https://github.com/crevissepartners/projmux/commit/e974e46e59ee59596d01c8d92288e65350149205))
* **theme:** public schema expansion + Settings merge (Phase 6) ([#450](https://github.com/crevissepartners/projmux/issues/450)) ([a3e195f](https://github.com/crevissepartners/projmux/commit/a3e195f9b196f86fd7248131ae7b68aefb379e60))
* **theme:** semantic role map foundation + active pane tint (Phase 2) ([#445](https://github.com/crevissepartners/projmux/issues/445)) ([24146b0](https://github.com/crevissepartners/projmux/commit/24146b09773b02b1b52a4edc252841564ca4c604))
* **theme:** split foreground theme roles ([#463](https://github.com/crevissepartners/projmux/issues/463)) ([80c213e](https://github.com/crevissepartners/projmux/commit/80c213eae28beb37307184e7e6b68d7a5d935169))
* **theme:** split status background defaults ([#469](https://github.com/crevissepartners/projmux/issues/469)) ([0ae6e9d](https://github.com/crevissepartners/projmux/commit/0ae6e9d9875a59d4b5f92da16be3bee062843780))
* **theme:** state/severity + AI status role migration (Phase 3) ([#446](https://github.com/crevissepartners/projmux/issues/446)) ([1dc6fd8](https://github.com/crevissepartners/projmux/commit/1dc6fd8a7ce8d5aeac0ddf3ffde00dba2d827495))
* **theme:** statusbar segment role migration (Phase 4) ([#447](https://github.com/crevissepartners/projmux/issues/447)) ([68a8f77](https://github.com/crevissepartners/projmux/commit/68a8f7770f98d8731a847e7c1e95bb371ab198aa))
* **theme:** theme remaining pickers by default at the choke point ([#458](https://github.com/crevissepartners/projmux/issues/458)) ([4a72eca](https://github.com/crevissepartners/projmux/commit/4a72ecab615a11771dfed023c32d92f08b6d1e6c))


### Bug Fixes

* couple settings keymap saves to tmux apply ([#437](https://github.com/crevissepartners/projmux/issues/437)) ([cb9317e](https://github.com/crevissepartners/projmux/commit/cb9317e4db63a4a4f660b46277a350a494428e65))
* derive popup close aliases from keybinding catalog ([#435](https://github.com/crevissepartners/projmux/issues/435)) ([02404f3](https://github.com/crevissepartners/projmux/commit/02404f3211a81ff872b5ebb910fd499ad96f4a2f))
* **i18n:** honor global config [ui] locale in picker chrome localization ([#456](https://github.com/crevissepartners/projmux/issues/456)) ([cbb6903](https://github.com/crevissepartners/projmux/commit/cbb6903527d514d23400fa5873215d5b2a671143))
* **i18n:** settingsLocale honors global config [ui] locale (footers/labels) ([#457](https://github.com/crevissepartners/projmux/issues/457)) ([bf377f7](https://github.com/crevissepartners/projmux/commit/bf377f7039dda9869d1297f620916b865b64483c))
* **theme:** apply global theme to generated tmux chrome ([#453](https://github.com/crevissepartners/projmux/issues/453)) ([b3399b6](https://github.com/crevissepartners/projmux/commit/b3399b68b2d97860949ffd2efa3c4aca5ec57131))
* **theme:** clarify preset contrast intent ([#467](https://github.com/crevissepartners/projmux/issues/467)) ([bcd1c3e](https://github.com/crevissepartners/projmux/commit/bcd1c3e7924b47a2f581a65582547eae9a37c978))
* **theme:** darken active surfaces ([#472](https://github.com/crevissepartners/projmux/issues/472)) ([fe33715](https://github.com/crevissepartners/projmux/commit/fe33715a32d4aea4e78a38788a7c905445770a07))
* **theme:** darken readable preset surfaces ([#470](https://github.com/crevissepartners/projmux/issues/470)) ([3c98f4d](https://github.com/crevissepartners/projmux/commit/3c98f4d5134eab30491ed268ac03adbc7f87c8ba))
* **theme:** retune blue hour pane contrast ([#471](https://github.com/crevissepartners/projmux/issues/471)) ([69f2178](https://github.com/crevissepartners/projmux/commit/69f2178fe51fd2a280d832ab6ffed02e9c105dc6))
* **theme:** separate picker surface from pane background ([#468](https://github.com/crevissepartners/projmux/issues/468)) ([b8a8283](https://github.com/crevissepartners/projmux/commit/b8a82832b8b1822cf1f8c3a2589a4182a2d94069))
* **theme:** tune inspired preset pane colors ([#466](https://github.com/crevissepartners/projmux/issues/466)) ([18808df](https://github.com/crevissepartners/projmux/commit/18808df033b672a4fe3869078e61fda11222db5e))
* **ui:** align pane labels in tmux and recent windows ([#438](https://github.com/crevissepartners/projmux/issues/438)) ([75279ae](https://github.com/crevissepartners/projmux/commit/75279ae39af3dc92a6a218771f60925519c9c415))
* **ui:** restore active pane border chip ([#439](https://github.com/crevissepartners/projmux/issues/439)) ([024711e](https://github.com/crevissepartners/projmux/commit/024711e0a958097639decf287a2430c865bdde0c))

## [0.7.0](https://github.com/crevissepartners/projmux/compare/v0.6.7...v0.7.0) (2026-06-19)


### ⚠ BREAKING CHANGES

* **legacy:** Old keymap.toml entries using the dropped legacy action ids (sessionizer-sidebar, notify-sidebar, session-popup, ai-split-picker-right, ai-split-settings, sessionizer) no longer bind and are silently ignored; rebind under the canonical action ids. The catalog PrefixChord remnants for SessionPopupToggle (b), ProjectSwitcherToggle (f), rename-window (R), ai-split-right (r), ai-split-down (l), current-project-session (g), and toggle-mouse (M) are removed.

### Features

* add notify sidebar group fold and ack ([#413](https://github.com/crevissepartners/projmux/issues/413)) ([8da417a](https://github.com/crevissepartners/projmux/commit/8da417a09c5cc8561939742dead6664d3365b190))
* add recent windows phase 0 model ([#415](https://github.com/crevissepartners/projmux/issues/415)) ([c9795fa](https://github.com/crevissepartners/projmux/commit/c9795faa10ca977d999cdede1ba36419106ec050))
* add recent windows picker ([#418](https://github.com/crevissepartners/projmux/issues/418)) ([6f46cc5](https://github.com/crevissepartners/projmux/commit/6f46cc5ed965909e52fa1436c885e95601a54cb0))
* clean stale notify groups on enter ([#417](https://github.com/crevissepartners/projmux/issues/417)) ([a26b03c](https://github.com/crevissepartners/projmux/commit/a26b03c684ac63d4bf3a1f8841491f44c3997321))
* flatten settings keybinding keys ([#410](https://github.com/crevissepartners/projmux/issues/410)) ([5271b50](https://github.com/crevissepartners/projmux/commit/5271b50e2a341c954cf573c8ae8354ab1bb1f4bb))
* focus and ack notify groups on enter ([#416](https://github.com/crevissepartners/projmux/issues/416)) ([940d2b1](https://github.com/crevissepartners/projmux/commit/940d2b155074921ea0cb356dfb9a6938b65a6a3e))
* group notify sidebar by pane ([#411](https://github.com/crevissepartners/projmux/issues/411)) ([df41ceb](https://github.com/crevissepartners/projmux/commit/df41cebb44ee899996fd0b8b0c68310c908552a6))
* **keybindings:** clean up settings edit keys coverage ([#407](https://github.com/crevissepartners/projmux/issues/407)) ([15596da](https://github.com/crevissepartners/projmux/commit/15596da0f802b17ffeae295d46833b2d0d833bc4))
* **keybindings:** make Alt-3 open recent windows ([#420](https://github.com/crevissepartners/projmux/issues/420)) ([b95755a](https://github.com/crevissepartners/projmux/commit/b95755a047bba8ea0826a0fc75fdbdcf499aff23))
* **keybindings:** preview-only action list hierarchy (Phase 0.7) ([#433](https://github.com/crevissepartners/projmux/issues/433)) ([dcca408](https://github.com/crevissepartners/projmux/commit/dcca40899d00e250809f7721349fd9646c5dddb2))
* polish notify grouped sidebar card IA ([#412](https://github.com/crevissepartners/projmux/issues/412)) ([f100ef9](https://github.com/crevissepartners/projmux/commit/f100ef9fc67edd4b5c728021509546a9b9d3f8d8))
* **recent-windows:** Alt-3 card badge visibility and visual polish (Phase 6) ([#426](https://github.com/crevissepartners/projmux/issues/426)) ([a8d123e](https://github.com/crevissepartners/projmux/commit/a8d123e114ea07428244f0cb4fab1ec393af9ade))
* **recent-windows:** current window visible CURRENT no-op row (Phase 7) ([#427](https://github.com/crevissepartners/projmux/issues/427)) ([137dbc0](https://github.com/crevissepartners/projmux/commit/137dbc0501b4dbe8ad54e85e231be901489f4ab6))
* **recent-windows:** default cursor to first non-current row, flat line-2 perceived titles (Phase 9) ([#429](https://github.com/crevissepartners/projmux/issues/429)) ([8a8c3e6](https://github.com/crevissepartners/projmux/commit/8a8c3e632edcb9c11ba48b37ea472298adbbbe85))
* **recent-windows:** drop CURRENT badge, dedupe card context, richer pane preview (Phase 8) ([#428](https://github.com/crevissepartners/projmux/issues/428)) ([ddadc72](https://github.com/crevissepartners/projmux/commit/ddadc724ae2cb089c07277daf057fbabc9d110a2))
* **recent-windows:** polish Alt-3 card badge visibility (Phase 6) ([a8d123e](https://github.com/crevissepartners/projmux/commit/a8d123e114ea07428244f0cb4fab1ec393af9ade))
* **recent-windows:** polish Alt-3 picker card information hierarchy ([#425](https://github.com/crevissepartners/projmux/issues/425)) ([4f14ac2](https://github.com/crevissepartners/projmux/commit/4f14ac27d8bcee98f76489364eb58eac91be2c67))
* **recent-windows:** show current window as CURRENT no-op row (Phase 7) ([137dbc0](https://github.com/crevissepartners/projmux/commit/137dbc0501b4dbe8ad54e85e231be901489f4ab6))
* record recent windows at runtime ([#423](https://github.com/crevissepartners/projmux/issues/423)) ([0dfd859](https://github.com/crevissepartners/projmux/commit/0dfd85961263a7016addc991dce7c5d1e4c5dae6))


### Bug Fixes

* **notify:** clarify sidebar child counts ([#419](https://github.com/crevissepartners/projmux/issues/419)) ([4ab591e](https://github.com/crevissepartners/projmux/commit/4ab591e3ae7f52f1333d35cd4001639b875b4026))
* **notify:** classify gone targets from real tmux inventory ([#424](https://github.com/crevissepartners/projmux/issues/424)) ([a4003e8](https://github.com/crevissepartners/projmux/commit/a4003e853c6d0face5ab3d6c200ce214ea5bd031))
* **notify:** focus inactive targets ([#422](https://github.com/crevissepartners/projmux/issues/422)) ([b5c793f](https://github.com/crevissepartners/projmux/commit/b5c793fff0e3094d06fecab5c21b487fadc938c7))
* **recent-windows:** show last-visit absolute time in local timezone (Phase 0) ([#432](https://github.com/crevissepartners/projmux/issues/432)) ([845e70e](https://github.com/crevissepartners/projmux/commit/845e70eda14d3213400c09b72badc230a1259320))
* route recent windows through popup toggle ([#421](https://github.com/crevissepartners/projmux/issues/421)) ([fa36de8](https://github.com/crevissepartners/projmux/commit/fa36de8b1587f2b680b3fe059fd5d4479a228d61))
* **settings:** simplify keybinding action detail UI ([#409](https://github.com/crevissepartners/projmux/issues/409)) ([c7ee35e](https://github.com/crevissepartners/projmux/commit/c7ee35e86496dca8224f10d473ba42ec16a75884))
* stabilize notify sidebar group cards ([#414](https://github.com/crevissepartners/projmux/issues/414)) ([2d8a3f2](https://github.com/crevissepartners/projmux/commit/2d8a3f246588933900892ea0bdc847f94f1d6be2))


### Miscellaneous Chores

* **legacy:** drop keybinding LegacyIDs + PrefixChord remnants (Phase 4) ([#434](https://github.com/crevissepartners/projmux/issues/434)) ([0bf3819](https://github.com/crevissepartners/projmux/commit/0bf381972fd001c562382f5c883075ca7b45baa2))

## [0.6.7](https://github.com/crevissepartners/projmux/compare/v0.6.6...v0.6.7) (2026-06-04)


### Features

* add AI provider metadata registry ([#392](https://github.com/crevissepartners/projmux/issues/392)) ([a957662](https://github.com/crevissepartners/projmux/commit/a957662ac58c585b90c09cb6c102f0af711e3df4))
* **ai:** add antigravity launch support ([#391](https://github.com/crevissepartners/projmux/issues/391)) ([6946e1f](https://github.com/crevissepartners/projmux/commit/6946e1f9b6b9bc89ebbb73d7fd05b34695dee8f2))
* **ai:** add antigravity notify ingest ([#398](https://github.com/crevissepartners/projmux/issues/398)) ([fa4cc21](https://github.com/crevissepartners/projmux/commit/fa4cc217b62324347f0803e0f50654f0b0bdebd4))
* **ai:** add antigravity session state usage ([#400](https://github.com/crevissepartners/projmux/issues/400)) ([5e31d94](https://github.com/crevissepartners/projmux/commit/5e31d94578ebb0e41cb4764aa93a806cb4a6ec41))
* propagate native picker badge styles ([#394](https://github.com/crevissepartners/projmux/issues/394)) ([d2d8cff](https://github.com/crevissepartners/projmux/commit/d2d8cff29dc207c8ce9e24d7567e347d6e0b26cf))
* refresh notify sidebar actions in native picker ([#397](https://github.com/crevissepartners/projmux/issues/397)) ([23d34c4](https://github.com/crevissepartners/projmux/commit/23d34c405113893e80f6fcced6de6c55af55e7b9))
* refresh notify sidebar on queue writes ([#402](https://github.com/crevissepartners/projmux/issues/402)) ([1e159b4](https://github.com/crevissepartners/projmux/commit/1e159b4e7fb5c19a29102aaa0606b1d06bc7e15b))
* refresh sessionizer kill in native sidebar ([#399](https://github.com/crevissepartners/projmux/issues/399)) ([252cd33](https://github.com/crevissepartners/projmux/commit/252cd33f52132a50b43496c5c434ad401d2c83ab))
* reuse existing AI split panes ([#388](https://github.com/crevissepartners/projmux/issues/388)) ([c3bb41e](https://github.com/crevissepartners/projmux/commit/c3bb41e383fb1809145b640c90ad4d1c0f2019f2))
* **shell:** unify welcome update prompt ([#401](https://github.com/crevissepartners/projmux/issues/401)) ([1e328c2](https://github.com/crevissepartners/projmux/commit/1e328c27ef9fe2f2f37e1d259750b87901f224b6))


### Bug Fixes

* **ai:** restore split as new pane ([#403](https://github.com/crevissepartners/projmux/issues/403)) ([9971cc8](https://github.com/crevissepartners/projmux/commit/9971cc8246ad487df2cae5ee49b0ab890d3e3836))
* consume response-complete live badges ([#395](https://github.com/crevissepartners/projmux/issues/395)) ([43fa936](https://github.com/crevissepartners/projmux/commit/43fa9364388ed4b5ac15ad283e7ade373e9f1677))
* filter usage HUD by enabled agents ([#385](https://github.com/crevissepartners/projmux/issues/385)) ([cf1a1a7](https://github.com/crevissepartners/projmux/commit/cf1a1a732c031b116fdb9c54d0050f339e1ff08f))
* gate focus osfocus by desktop notify mode ([#393](https://github.com/crevissepartners/projmux/issues/393)) ([d67f9bc](https://github.com/crevissepartners/projmux/commit/d67f9bc781da604bde0eb95f348892fadd8ff761))
* **settings:** propagate saved locale to picker chrome ([#404](https://github.com/crevissepartners/projmux/issues/404)) ([0454884](https://github.com/crevissepartners/projmux/commit/04548844330e1e58b3c8b890f1c98c5a86cb348f))
* style native picker popup predraw body ([#396](https://github.com/crevissepartners/projmux/issues/396)) ([d499251](https://github.com/crevissepartners/projmux/commit/d4992515cd1be2aa80c88b21b3e1ce4125508092))

## [0.6.6](https://github.com/crevissepartners/projmux/compare/v0.6.5...v0.6.6) (2026-06-02)


### Features

* add AI agent enablement settings ([#381](https://github.com/crevissepartners/projmux/issues/381)) ([b7f72fb](https://github.com/crevissepartners/projmux/commit/b7f72fbb318dd8ec6b10e3c0642c0d316e03234b))
* add AI badge display styles ([#374](https://github.com/crevissepartners/projmux/issues/374)) ([e9ca5e6](https://github.com/crevissepartners/projmux/commit/e9ca5e647c885eccfd496b8aaf91bb539beaf564))
* add AI semantic badge state contract ([#370](https://github.com/crevissepartners/projmux/issues/370)) ([3b32f76](https://github.com/crevissepartners/projmux/commit/3b32f7679a6775daf20d6d83fee5f215ba19519c))
* cover Settings picker i18n ([#359](https://github.com/crevissepartners/projmux/issues/359)) ([429f159](https://github.com/crevissepartners/projmux/commit/429f159d8b1454f0943a74fd87dcdc577e6ff11c))
* gate AI split launches by enabled agents ([#382](https://github.com/crevissepartners/projmux/issues/382)) ([774e0dd](https://github.com/crevissepartners/projmux/commit/774e0dda9a3ae29408d206b81af2bd5990e6c731))
* harden AI semantic badge theme roles ([#375](https://github.com/crevissepartners/projmux/issues/375)) ([8418c1a](https://github.com/crevissepartners/projmux/commit/8418c1a9d2ab383190eddc82c2d4926759b66e49))
* render AI semantic status badges ([#371](https://github.com/crevissepartners/projmux/issues/371)) ([d910f4d](https://github.com/crevissepartners/projmux/commit/d910f4d01e5070a0a6f85047ee7a8f7970916076))


### Bug Fixes

* clamp native picker row width ([#380](https://github.com/crevissepartners/projmux/issues/380)) ([d5390d3](https://github.com/crevissepartners/projmux/commit/d5390d30b950e8a478c23643a25526ca1f8550dd))
* drop sidebar switch metadata lines ([#366](https://github.com/crevissepartners/projmux/issues/366)) ([44eff9c](https://github.com/crevissepartners/projmux/commit/44eff9cc5dc2170cb99723665776f0210dbe1b38))
* fill native picker app background ([#383](https://github.com/crevissepartners/projmux/issues/383)) ([8f0b984](https://github.com/crevissepartners/projmux/commit/8f0b984f8544691567f6c0440193435ea49064a3))
* keep Alt-1 branch chip compact ([#369](https://github.com/crevissepartners/projmux/issues/369)) ([804135e](https://github.com/crevissepartners/projmux/commit/804135e6f7e88fe97b670f9ea8a263f5f03bb5dd))
* keep Alt-1 sidebar rows compact ([#364](https://github.com/crevissepartners/projmux/issues/364)) ([75d9c82](https://github.com/crevissepartners/projmux/commit/75d9c82a8209be3f8f4431d806cf150a9de4a0a5))
* keep appearance parent rows inside native frame ([#384](https://github.com/crevissepartners/projmux/issues/384)) ([c5886af](https://github.com/crevissepartners/projmux/commit/c5886afad1b6036bdabbeff251a848f30a8dd8ae))
* **npm:** generate optional package metadata at staging ([#362](https://github.com/crevissepartners/projmux/issues/362)) ([3e1b10e](https://github.com/crevissepartners/projmux/commit/3e1b10e5f790aa7ae8d991a4a1a740b99c99688e))
* persist desktop notification setting ([#379](https://github.com/crevissepartners/projmux/issues/379)) ([9dc71a0](https://github.com/crevissepartners/projmux/commit/9dc71a0bad724140d5ef8bf1f70b797dc5305a02))
* preserve legacy attention window rows ([#373](https://github.com/crevissepartners/projmux/issues/373)) ([9e79302](https://github.com/crevissepartners/projmux/commit/9e793022cf22206e91361c7b0f96569c14c6c2a4))
* reserve blank Alt-1 sidebar lanes ([#368](https://github.com/crevissepartners/projmux/issues/368)) ([d007ddb](https://github.com/crevissepartners/projmux/commit/d007ddbfa01b4597b886e6bbe6989a8990e17527))
* restore Alt-1 sidebar card rows ([#367](https://github.com/crevissepartners/projmux/issues/367)) ([cf7c716](https://github.com/crevissepartners/projmux/commit/cf7c716ad7160088fb28bcf2b8f2ef761ad8790a))
* reuse palette warning for AI badges ([#372](https://github.com/crevissepartners/projmux/issues/372)) ([e5b8031](https://github.com/crevissepartners/projmux/commit/e5b8031efcd4e3195e7a169c02829b29e7098384))
* simplify native picker titlebar ANSI ([#358](https://github.com/crevissepartners/projmux/issues/358)) ([6942fd2](https://github.com/crevissepartners/projmux/commit/6942fd272503b13dcb49c0547f061940611cf796))
* soften window-list attention badge ([#365](https://github.com/crevissepartners/projmux/issues/365)) ([a8db0d2](https://github.com/crevissepartners/projmux/commit/a8db0d2a1c92808e014870f5251d0a7886954996))
* stabilize Alt-1 sidebar row geometry ([#360](https://github.com/crevissepartners/projmux/issues/360)) ([092fff9](https://github.com/crevissepartners/projmux/commit/092fff9dde41f8ce8b78b2e212fc4ab4e70a93da))
* **statusbar:** clean visible notify settings chrome ([#355](https://github.com/crevissepartners/projmux/issues/355)) ([8bd4544](https://github.com/crevissepartners/projmux/commit/8bd4544118478bed01f120886a0857404fc5d99c))


### Performance Improvements

* improve Alt-1 sidebar first paint ([#357](https://github.com/crevissepartners/projmux/issues/357)) ([533f273](https://github.com/crevissepartners/projmux/commit/533f2733b9fd7ea87a018659f3bbc8e0bd89ff3b))

## [0.6.5](https://github.com/crevissepartners/projmux/compare/v0.6.4...v0.6.5) (2026-05-21)


### Features

* add locale formatter primitives ([9c9ed25](https://github.com/crevissepartners/projmux/commit/9c9ed2593a234ddf86ba6747191598bfcf0df096))
* add theme resolver foundation ([074eee8](https://github.com/crevissepartners/projmux/commit/074eee8b1944e8975c00b02faf97d12d303fca95))
* **globalization:** add locale settings override ([#353](https://github.com/crevissepartners/projmux/issues/353)) ([eb363d3](https://github.com/crevissepartners/projmux/commit/eb363d33383666ca069624c54b69082474c72436))
* **globalization:** add phase 2 locale format primitives ([#345](https://github.com/crevissepartners/projmux/issues/345)) ([9c9ed25](https://github.com/crevissepartners/projmux/commit/9c9ed2593a234ddf86ba6747191598bfcf0df096))
* **globalization:** localize settings guidance ([#351](https://github.com/crevissepartners/projmux/issues/351)) ([18b84af](https://github.com/crevissepartners/projmux/commit/18b84af9f4bb55b8224f80173c913843670bcee1))
* localize notify AI messages ([#348](https://github.com/crevissepartners/projmux/issues/348)) ([a141743](https://github.com/crevissepartners/projmux/commit/a14174359500d420f2d720082ea2189f34dcc055))
* **theme:** add resolver foundation ([#347](https://github.com/crevissepartners/projmux/issues/347)) ([074eee8](https://github.com/crevissepartners/projmux/commit/074eee8b1944e8975c00b02faf97d12d303fca95))
* **theme:** add settings editor ([#352](https://github.com/crevissepartners/projmux/issues/352)) ([db5678e](https://github.com/crevissepartners/projmux/commit/db5678e3c31f0db8d81c0b5b63ae0d840930eb85))
* **theme:** apply background render tokens ([#349](https://github.com/crevissepartners/projmux/issues/349)) ([eb83444](https://github.com/crevissepartners/projmux/commit/eb83444a365f7488595c3cca71fa5585756276a4))
* **theme:** surface desired font status ([#350](https://github.com/crevissepartners/projmux/issues/350)) ([a10ec9b](https://github.com/crevissepartners/projmux/commit/a10ec9b5c5399ba992762e1ff4dcfd9cae8aaa2c))

## [0.6.4](https://github.com/crevissepartners/projmux/compare/v0.6.3...v0.6.4) (2026-05-21)


### Features

* add mux inventory read API ([#300](https://github.com/crevissepartners/projmux/issues/300)) ([8577bbd](https://github.com/crevissepartners/projmux/commit/8577bbd967ebfcc187112e5516b44710ffcb00dd))
* add mux runner wrapper ([#297](https://github.com/crevissepartners/projmux/issues/297)) ([3bc6a71](https://github.com/crevissepartners/projmux/commit/3bc6a718172e54ebdc08d19b16854c8a0cba5779))
* add native psmux shell entry smoke ([#308](https://github.com/crevissepartners/projmux/issues/308)) ([f4f48d3](https://github.com/crevissepartners/projmux/commit/f4f48d30d063f6dfa4b2d2904ca821817d86c083))
* add psmux ai split mvp ([#311](https://github.com/crevissepartners/projmux/issues/311)) ([92b1bb8](https://github.com/crevissepartners/projmux/commit/92b1bb81f7d94117e9383c0831cd22242713a1a1))
* add psmux app session foundation ([#310](https://github.com/crevissepartners/projmux/issues/310)) ([928ba75](https://github.com/crevissepartners/projmux/commit/928ba75415359ba7ccd4a8c084dec08cfba2099c))
* add psmux project switch entrypoint ([#312](https://github.com/crevissepartners/projmux/issues/312)) ([83a3130](https://github.com/crevissepartners/projmux/commit/83a3130c61115d66053ed06f068f0ce107e4a844))
* add semantic mux pane option API ([#299](https://github.com/crevissepartners/projmux/issues/299)) ([5264d41](https://github.com/crevissepartners/projmux/commit/5264d417c88cd5ec057e6b2a190b719239ee7b4c))
* add semantic palette foundation ([#334](https://github.com/crevissepartners/projmux/issues/334)) ([701d606](https://github.com/crevissepartners/projmux/commit/701d6062ef327944336f821eeba5b9c2bf0a846f))
* complete visual palette state slice ([#333](https://github.com/crevissepartners/projmux/issues/333)) ([af31f2b](https://github.com/crevissepartners/projmux/commit/af31f2b5187b7e71291d600a80ba5a773bbd056d))
* complete visual palette theme handoff ([#335](https://github.com/crevissepartners/projmux/issues/335)) ([bb6f81f](https://github.com/crevissepartners/projmux/commit/bb6f81f052dd3f172bc0402eba9f1fd97eef602d))
* define psmux command rendering policy ([#307](https://github.com/crevissepartners/projmux/issues/307)) ([4288410](https://github.com/crevissepartners/projmux/commit/4288410033ffa1ef70637bd789a430450b68e775))
* extract interactive mux API ([#302](https://github.com/crevissepartners/projmux/issues/302)) ([fd7d23f](https://github.com/crevissepartners/projmux/commit/fd7d23f4166abc2b35053ce039dd4f11be5f3a3d))
* extract mux lifecycle split hook APIs ([#303](https://github.com/crevissepartners/projmux/issues/303)) ([5e1a0ba](https://github.com/crevissepartners/projmux/commit/5e1a0baf87ff45a9728c6d1430895ba86c0c19ef))
* **globalization:** add phase 1 catalog foundation ([#344](https://github.com/crevissepartners/projmux/issues/344)) ([7243f80](https://github.com/crevissepartners/projmux/commit/7243f8097f222fad6ef30c9277ff764d957dd224))
* **globalization:** complete phase 0 inventory contract ([29f2129](https://github.com/crevissepartners/projmux/commit/29f21294880fa0f174de3e9101b99f0cef67aa09))
* **keybindings:** reorganize keybinding surface ([#316](https://github.com/crevissepartners/projmux/issues/316)) ([d4e4af0](https://github.com/crevissepartners/projmux/commit/d4e4af098fd1a3eb82c039eb3cfd90710ab8af9b))


### Bug Fixes

* align pane border and git badge colors ([2649f6b](https://github.com/crevissepartners/projmux/commit/2649f6b98994b018e978c8082f4809db6ffd51cf))
* align tmux window naming metadata ([#301](https://github.com/crevissepartners/projmux/issues/301)) ([0af72b6](https://github.com/crevissepartners/projmux/commit/0af72b665e5053a3407262b0c0f81edbfba5add8))
* hide AI notify target labels ([#342](https://github.com/crevissepartners/projmux/issues/342)) ([7b8e393](https://github.com/crevissepartners/projmux/commit/7b8e39328b0f50bfa9566e700cfa23694d9aec8e))
* improve AI notify sidebar layout ([#343](https://github.com/crevissepartners/projmux/issues/343)) ([e2f27ad](https://github.com/crevissepartners/projmux/commit/e2f27adb0839bfe53fe67a4c30c05151a42c96ff))
* isolate trust gate popup from sidebar ([#314](https://github.com/crevissepartners/projmux/issues/314)) ([54dbf1d](https://github.com/crevissepartners/projmux/commit/54dbf1d7bf22127f0762ff7094e9ad63a9e179fe))
* **keybindings:** allow plain aliases for transport actions ([#324](https://github.com/crevissepartners/projmux/issues/324)) ([a46a2ad](https://github.com/crevissepartners/projmux/commit/a46a2ad026ac829d33a9123b93e3b5374424ce57))
* **keybindings:** prefix sidebar action labels ([#322](https://github.com/crevissepartners/projmux/issues/322)) ([272130d](https://github.com/crevissepartners/projmux/commit/272130dd14f0a4ae5f4eb23b44c31b98e93d9a3e))
* **keybindings:** remove UserKey CSI-u route ([#319](https://github.com/crevissepartners/projmux/issues/319)) ([31e1f6e](https://github.com/crevissepartners/projmux/commit/31e1f6e65acfc0da486886a3f9f6f9d0ce2294a5))
* **keybindings:** restore transport-dependent arrow binds ([#321](https://github.com/crevissepartners/projmux/issues/321)) ([769bf48](https://github.com/crevissepartners/projmux/commit/769bf486b0b19140dcd1bb9e3257e77c592d80a0))
* **keybindings:** show readable settings labels ([#317](https://github.com/crevissepartners/projmux/issues/317)) ([3097b0f](https://github.com/crevissepartners/projmux/commit/3097b0fa43a41a26b06bfa8ee823eb9a86a7f920))
* **keybindings:** surface picker and movement actions ([#318](https://github.com/crevissepartners/projmux/issues/318)) ([b7ffe1b](https://github.com/crevissepartners/projmux/commit/b7ffe1b617358581d39c4e5005429649690298ac))
* **keybindings:** unbind retired key routes ([#326](https://github.com/crevissepartners/projmux/issues/326)) ([d04427c](https://github.com/crevissepartners/projmux/commit/d04427cb9ac3b6c278654ca226c56fc02adf1001))
* prefer show-options for mux option reads ([#305](https://github.com/crevissepartners/projmux/issues/305)) ([f363f80](https://github.com/crevissepartners/projmux/commit/f363f8022791bfc3785ba7e81afad2746f0b49c2))
* preserve lead topic pane color ([#337](https://github.com/crevissepartners/projmux/issues/337)) ([b8bbf6f](https://github.com/crevissepartners/projmux/commit/b8bbf6f7646a24fbe3a5224b31fe8bbaf989456b))
* remove user-key csi-u route ([31e1f6e](https://github.com/crevissepartners/projmux/commit/31e1f6e65acfc0da486886a3f9f6f9d0ce2294a5))
* render ready pane border green ([#338](https://github.com/crevissepartners/projmux/issues/338)) ([d69d98c](https://github.com/crevissepartners/projmux/commit/d69d98cd87eb54993b498127e4a0f3f8d7e4472e))
* render sidebar footer key guides from keymap ([#341](https://github.com/crevissepartners/projmux/issues/341)) ([d0b2e52](https://github.com/crevissepartners/projmux/commit/d0b2e52cfbab1c7c36786a37850f057a95b03f45))
* separate AI notification body labels ([#340](https://github.com/crevissepartners/projmux/issues/340)) ([b994b61](https://github.com/crevissepartners/projmux/commit/b994b613ad444ac6380be2f5e333c52a8d2f60f6))
* separate attention palette from AI state ([#330](https://github.com/crevissepartners/projmux/issues/330)) ([6302ad4](https://github.com/crevissepartners/projmux/commit/6302ad4dbb9f0ab743a2a140ec3b9a29e8cb1d0d))
* **settings:** show welcome in native viewer ([#331](https://github.com/crevissepartners/projmux/issues/331)) ([4f2a656](https://github.com/crevissepartners/projmux/commit/4f2a65617e8cb8fc6f4bbe90375df0d01156c34e))
* stabilize psmux project switch and agent lookup ([#313](https://github.com/crevissepartners/projmux/issues/313)) ([d0270ae](https://github.com/crevissepartners/projmux/commit/d0270ae58251e0b7b5206ec0710bf99a9cdffcb6))
* **statusbar:** prevent popup wait-key layout shift ([#315](https://github.com/crevissepartners/projmux/issues/315)) ([4c347f4](https://github.com/crevissepartners/projmux/commit/4c347f4d222060ee3e40158ca658774a27d4c4a5))
* **tmux:** recover stale popup markers ([#323](https://github.com/crevissepartners/projmux/issues/323)) ([1c075da](https://github.com/crevissepartners/projmux/commit/1c075da082d28f7a737c2142a48c110781bed0f2))
* **ui:** align picker and statusbar chrome ([#325](https://github.com/crevissepartners/projmux/issues/325)) ([8ba09f5](https://github.com/crevissepartners/projmux/commit/8ba09f5595fd4fddc35ea3af534b012f1b6ec270))
* **ui:** align visual palette chrome ([#327](https://github.com/crevissepartners/projmux/issues/327)) ([c40b77e](https://github.com/crevissepartners/projmux/commit/c40b77ecc610bda63891937e9753de581d81e532))
* **ui:** remove statusbar settings edge gap ([#332](https://github.com/crevissepartners/projmux/issues/332)) ([5ba58fc](https://github.com/crevissepartners/projmux/commit/5ba58fc6860dd18b244e14634798eddbf9f9d839))
* **ui:** style settings chip row right edge ([#328](https://github.com/crevissepartners/projmux/issues/328)) ([ac873b1](https://github.com/crevissepartners/projmux/commit/ac873b13df33678c7e4fa7fe242cb9125f6eaa3a))
* unblock native windows build ([#304](https://github.com/crevissepartners/projmux/issues/304)) ([ea44b0b](https://github.com/crevissepartners/projmux/commit/ea44b0b9f25c050687908343b52b41d4c8e2bde1))
* update windows native doctor policy ([#306](https://github.com/crevissepartners/projmux/issues/306)) ([5bb9e55](https://github.com/crevissepartners/projmux/commit/5bb9e552038577d8e8b71f703f5954d4efb587f9))
* **welcome:** revisit until version skip ([#329](https://github.com/crevissepartners/projmux/issues/329)) ([fcece33](https://github.com/crevissepartners/projmux/commit/fcece338a4e4cfcc9e3bc4a7deeb3db00847f95c))

## [0.6.3](https://github.com/crevissepartners/projmux/compare/v0.6.2...v0.6.3) (2026-05-14)


### Bug Fixes

* clean up notify sidebar keymap ([#294](https://github.com/crevissepartners/projmux/issues/294)) ([ef11881](https://github.com/crevissepartners/projmux/commit/ef118812156a3724c36ae7f466451cddcfd142ba))

## [0.6.2](https://github.com/crevissepartners/projmux/compare/v0.6.1...v0.6.2) (2026-05-14)


### Features

* add projmux quit lifecycle ([#278](https://github.com/crevissepartners/projmux/issues/278)) ([5d302a9](https://github.com/crevissepartners/projmux/commit/5d302a9fb887f96f1ee5afababae80855fd60197))
* **ai:** add direct split agent override ([#287](https://github.com/crevissepartners/projmux/issues/287)) ([5041d74](https://github.com/crevissepartners/projmux/commit/5041d74106227ce578b7033790a6c39c2634098e))
* **notify:** configure AI hook quiet policy ([#276](https://github.com/crevissepartners/projmux/issues/276)) ([5b2857f](https://github.com/crevissepartners/projmux/commit/5b2857f0387e9e2922686128a7991c70f1eb8cf7))
* **notify:** make AI OS notifications transient ([#279](https://github.com/crevissepartners/projmux/issues/279)) ([d591a6d](https://github.com/crevissepartners/projmux/commit/d591a6d160f01145255ccfbe7df5c2ab4748358f))
* **notify:** tune AI notification consumption ([#273](https://github.com/crevissepartners/projmux/issues/273)) ([b712dc4](https://github.com/crevissepartners/projmux/commit/b712dc42c4c4bd03981b6ca8bf2d2d801c49c332))


### Bug Fixes

* **ai:** append split extra args to resolved agent ([#289](https://github.com/crevissepartners/projmux/issues/289)) ([35127f7](https://github.com/crevissepartners/projmux/commit/35127f77cdbb016b7c4dc982f4929c0fd642c223))
* append ai split agent extra args ([35127f7](https://github.com/crevissepartners/projmux/commit/35127f77cdbb016b7c4dc982f4929c0fd642c223))
* clip notify status body before metadata ([#282](https://github.com/crevissepartners/projmux/issues/282)) ([0bba0fe](https://github.com/crevissepartners/projmux/commit/0bba0fee4620c98a28fb21f11d1245e26f442fc6))
* **notify:** bulk ack stale AI rows ([#280](https://github.com/crevissepartners/projmux/issues/280)) ([3b89030](https://github.com/crevissepartners/projmux/commit/3b89030a49b57b24d0b171623b90be1be4013d9a))
* **notify:** clean old URI protocol markers ([#292](https://github.com/crevissepartners/projmux/issues/292)) ([bb1fdff](https://github.com/crevissepartners/projmux/commit/bb1fdff7c6c4a7b2ec879840e34fb0c3a1c1dd4f))
* **notify:** hide WSL toast click handler ([#284](https://github.com/crevissepartners/projmux/issues/284)) ([4e1b577](https://github.com/crevissepartners/projmux/commit/4e1b5774835da0211f0ad65f08d787ac0b5d37aa))
* **notify:** implement generic hook runtime notify ([#281](https://github.com/crevissepartners/projmux/issues/281)) ([2a2958f](https://github.com/crevissepartners/projmux/commit/2a2958f97edb442c081d7741b6e4eececf6175e2))
* **notify:** keep sidebar open after row ack ([#288](https://github.com/crevissepartners/projmux/issues/288)) ([77c812b](https://github.com/crevissepartners/projmux/commit/77c812be6443c09021813d3301df380189960a9b))
* **notify:** preserve WSL toast URI forwarding ([#285](https://github.com/crevissepartners/projmux/issues/285)) ([258e12a](https://github.com/crevissepartners/projmux/commit/258e12a9857c12ee225c16857085b73130fffb3f))
* **notify:** route WSL toast clicks through hidden cmd ([#290](https://github.com/crevissepartners/projmux/issues/290)) ([811ce46](https://github.com/crevissepartners/projmux/commit/811ce4651f51d23696681e53750e4dde5798b54f))
* **notify:** use WScript for WSL toast clicks ([#286](https://github.com/crevissepartners/projmux/issues/286)) ([7e3c7e7](https://github.com/crevissepartners/projmux/commit/7e3c7e71759da62603c1ff4afa82bd3bfa2eb591))
* prompt stale project hook trust in popups ([#275](https://github.com/crevissepartners/projmux/issues/275)) ([2b5755c](https://github.com/crevissepartners/projmux/commit/2b5755ce69bb4b5b177d5b1b7c18a4af09c24579))
* **sessionstate:** direct-start agent replay ([#283](https://github.com/crevissepartners/projmux/issues/283)) ([ae1ba21](https://github.com/crevissepartners/projmux/commit/ae1ba215476c0fb73032217ef47975f6986fb15e))
* **settings:** flatten appearance icon picker ([b0c91f0](https://github.com/crevissepartners/projmux/commit/b0c91f09110b1ce5e6595fdbcbd130ecfb2616a9))
* use exact tmux session targets ([#274](https://github.com/crevissepartners/projmux/issues/274)) ([c85df48](https://github.com/crevissepartners/projmux/commit/c85df48d607a15bd66ebb1489ba16515105c5d95))


### Reverts

* **settings:** expand loop-compacted presence checks back inline ([#267](https://github.com/crevissepartners/projmux/issues/267)) ([0c5e867](https://github.com/crevissepartners/projmux/commit/0c5e8675ef99b97214facac1abc9f91a032f249e))

## [0.6.1](https://github.com/crevissepartners/projmux/compare/v0.6.0...v0.6.1) (2026-05-13)


### Bug Fixes

* **badge:** decouple pane border badge from ai_state lifecycle ([#259](https://github.com/crevissepartners/projmux/issues/259)) ([1a85e87](https://github.com/crevissepartners/projmux/commit/1a85e8728f2821cb1b2515db63c03c173a680fce))
* correct statusbar row order ([#260](https://github.com/crevissepartners/projmux/issues/260)) ([bc61fd2](https://github.com/crevissepartners/projmux/commit/bc61fd23e4c7074c4311725e8cd2579f0d38deaf))
* polish statusbar controls ([#257](https://github.com/crevissepartners/projmux/issues/257)) ([8e57090](https://github.com/crevissepartners/projmux/commit/8e57090a943055e6b998c8377f08dcbead3bbd61))
* polish statusbar tabs and appearance icons ([#262](https://github.com/crevissepartners/projmux/issues/262)) ([e542317](https://github.com/crevissepartners/projmux/commit/e5423173b481d83d48168a355ec915b3aafcfe17))
* refine statusbar state button label ([#261](https://github.com/crevissepartners/projmux/issues/261)) ([b7b80a0](https://github.com/crevissepartners/projmux/commit/b7b80a0a4311388937898b37b165d03c27a392e9))

## [0.6.0](https://github.com/crevissepartners/projmux/compare/v0.5.3...v0.6.0) (2026-05-13)


### ⚠ BREAKING CHANGES

* Remove Codex legacy notify ingest/integration paths and the pane-startup lifecycle hook shim. Use Codex hooks and [startup] run instead.

### Features

* add manual session-state actions ([cc45d83](https://github.com/crevissepartners/projmux/commit/cc45d831734ff099dab4f7c543367d9ab2bcef1e))
* **ai:** add tmux bell fallback ([#219](https://github.com/crevissepartners/projmux/issues/219)) ([86e96aa](https://github.com/crevissepartners/projmux/commit/86e96aae952540aceeff2b7893b64f4b981546ca))
* **ai:** catalog hook notification bodies ([#217](https://github.com/crevissepartners/projmux/issues/217)) ([fa9fedb](https://github.com/crevissepartners/projmux/commit/fa9fedb06241629b66a1787414fe15109016bfe1))
* **ai:** handle Claude extra hook events ([#214](https://github.com/crevissepartners/projmux/issues/214)) ([4e9e047](https://github.com/crevissepartners/projmux/commit/4e9e047f7b4f1e8dde50def9cb66e07f9b162f6a))
* **ai:** ingest Claude hook events ([#211](https://github.com/crevissepartners/projmux/issues/211)) ([ba26ca0](https://github.com/crevissepartners/projmux/commit/ba26ca0252385c2405dd5350b0e1aefc1d7c4f85))
* **ai:** ingest Codex notify events ([bc9d94a](https://github.com/crevissepartners/projmux/commit/bc9d94af30cdfab89ad48e197753ce98a19bdb48))
* **ai:** integrate Claude hooks ([#212](https://github.com/crevissepartners/projmux/issues/212)) ([277b9d0](https://github.com/crevissepartners/projmux/commit/277b9d041c6a17c0d6c0f1a64483e5e82023c7d0))
* **ai:** integrate Codex hooks mode ([#220](https://github.com/crevissepartners/projmux/issues/220)) ([b6c9dcc](https://github.com/crevissepartners/projmux/commit/b6c9dcccb6591af5be2ed3f007b4ae252f60f807))
* **ai:** integrate Codex notify ([d55ec66](https://github.com/crevissepartners/projmux/commit/d55ec66f53db7df012500da8c91023e32c47ff0c))
* copy notification source install commands ([#241](https://github.com/crevissepartners/projmux/issues/241)) ([28d30bc](https://github.com/crevissepartners/projmux/commit/28d30bc2631fbb033a1753c820c59b8bd0b32a04))
* **doctor:** add AI notify integration diagnostics ([#222](https://github.com/crevissepartners/projmux/issues/222)) ([a5c7041](https://github.com/crevissepartners/projmux/commit/a5c70417e7a2369419d1aa79d4917ecf1fe796ae))
* **hooks:** add send-noti notification hook ([#190](https://github.com/crevissepartners/projmux/issues/190)) ([fbf1034](https://github.com/crevissepartners/projmux/commit/fbf1034e138a05085bed9e649401f688b6fe0498))
* **layout:** apply presets to live sessions ([#213](https://github.com/crevissepartners/projmux/issues/213)) ([75fbdc9](https://github.com/crevissepartners/projmux/commit/75fbdc92246f907b5a527454dcd000dd8e8fb32d))
* **layout:** honor fresh startup presets ([#218](https://github.com/crevissepartners/projmux/issues/218)) ([e454111](https://github.com/crevissepartners/projmux/commit/e454111e4acb4a8fb42b392869363c70f825d7ff))
* **layout:** list project presets ([6b854db](https://github.com/crevissepartners/projmux/commit/6b854db0de25b83d168fc2242d021d60c6dda666))
* **layout:** preview preset apply ([#210](https://github.com/crevissepartners/projmux/issues/210)) ([684099b](https://github.com/crevissepartners/projmux/commit/684099b606f4eb1c42301349b4f40e879524a5a7))
* **layout:** save project presets ([7a0a653](https://github.com/crevissepartners/projmux/commit/7a0a653669c4f8cab7d297fcbe4c0574087e760a))
* remove compatibility shims for 0.6.0 ([#253](https://github.com/crevissepartners/projmux/issues/253)) ([ca6691c](https://github.com/crevissepartners/projmux/commit/ca6691cf3d484443a701ee609312ee5fa76f70f4))
* **session-state:** capture hook resume metadata ([#228](https://github.com/crevissepartners/projmux/issues/228)) ([f94abe2](https://github.com/crevissepartners/projmux/commit/f94abe26dc0e7fa4a088166b1553f87256c08b1f))
* **session-state:** capture pane titles in snapshots ([#226](https://github.com/crevissepartners/projmux/issues/226)) ([66d9824](https://github.com/crevissepartners/projmux/commit/66d9824bbe51e0fe88c8616e38dfde6486a58930))
* **session-state:** derive Claude resume ids from transcripts ([#230](https://github.com/crevissepartners/projmux/issues/230)) ([2786313](https://github.com/crevissepartners/projmux/commit/2786313f169fdd52ce80e8598b54c7d62dbe3815))
* **session-state:** derive Codex resume ids from logs ([#231](https://github.com/crevissepartners/projmux/issues/231)) ([741577b](https://github.com/crevissepartners/projmux/commit/741577b4eaa8af464b8776a9167ecb55b6069478))
* **session-state:** refresh resume metadata before save ([#229](https://github.com/crevissepartners/projmux/issues/229)) ([4dd2101](https://github.com/crevissepartners/projmux/commit/4dd2101a2aa53e1d01061eacf86b000b0e1f3f17))
* **session-state:** surface resume metadata health ([#233](https://github.com/crevissepartners/projmux/issues/233)) ([0de4f06](https://github.com/crevissepartners/projmux/commit/0de4f06d75ed44e69ae1d37c57894a213ead0245))
* **sessionstate:** add manual actions ([#202](https://github.com/crevissepartners/projmux/issues/202)) ([cc45d83](https://github.com/crevissepartners/projmux/commit/cc45d831734ff099dab4f7c543367d9ab2bcef1e))
* **sessionstate:** add status popup actions ([efa3d9a](https://github.com/crevissepartners/projmux/commit/efa3d9af0038b59396c7e65520faaf249b216642))
* **sessionstate:** auto restore shell sessions ([#201](https://github.com/crevissepartners/projmux/issues/201)) ([857d9e7](https://github.com/crevissepartners/projmux/commit/857d9e7e15aa24c00ae31408db1994bd626ac0a7))
* **sessionstate:** autosave shell snapshots ([#196](https://github.com/crevissepartners/projmux/issues/196)) ([f444dd5](https://github.com/crevissepartners/projmux/commit/f444dd56769b51451ac3d1813f67ec6fc4cd5e88))
* **sessionstate:** replay startup recipes ([#195](https://github.com/crevissepartners/projmux/issues/195)) ([835c5ae](https://github.com/crevissepartners/projmux/commit/835c5ae97975fd167a2cb1ad2608e5200365534a))
* **sessionstate:** resume Codex sessions ([#194](https://github.com/crevissepartners/projmux/issues/194)) ([c157b28](https://github.com/crevissepartners/projmux/commit/c157b2824c5c8c5b79624d7e1904564968269b07))
* **sessionstate:** show status popup ([#200](https://github.com/crevissepartners/projmux/issues/200)) ([70c239c](https://github.com/crevissepartners/projmux/commit/70c239c5b89123d99af6300f9c0b70b953e73155))
* **settings:** add project session state view ([#227](https://github.com/crevissepartners/projmux/issues/227)) ([e16190f](https://github.com/crevissepartners/projmux/commit/e16190f9faab5f90d5be354c6b4493a79f3a051d))
* **settings:** complete roadmap settings UX ([#191](https://github.com/crevissepartners/projmux/issues/191)) ([bc12454](https://github.com/crevissepartners/projmux/commit/bc12454bd22452583efc37c973a5afced24de543))
* **settings:** expose session state controls ([#198](https://github.com/crevissepartners/projmux/issues/198)) ([7611bce](https://github.com/crevissepartners/projmux/commit/7611bce63c700094b175bed1b898746d5e3b278a))
* **settings:** show AI notify integration diagnostics ([#223](https://github.com/crevissepartners/projmux/issues/223)) ([736e2ad](https://github.com/crevissepartners/projmux/commit/736e2adf8f3847f07874c80f4e001be04d1817ea))
* **settings:** simplify keybinding capture ([bc0cd2c](https://github.com/crevissepartners/projmux/commit/bc0cd2c99034b2c079f5d6b231c9edc23665ce3e))
* **shell:** add startup picker ([#216](https://github.com/crevissepartners/projmux/issues/216)) ([a88d46b](https://github.com/crevissepartners/projmux/commit/a88d46b53b8ce1590f55e9fe6cadea3ac6059f79))
* **shell:** add startup session selectors ([#215](https://github.com/crevissepartners/projmux/issues/215)) ([0068194](https://github.com/crevissepartners/projmux/commit/006819428d410b5cbf87230d013f7f1047163d74))
* **shell:** show welcome popup on attach ([#192](https://github.com/crevissepartners/projmux/issues/192)) ([dd81cf4](https://github.com/crevissepartners/projmux/commit/dd81cf4c005692b3e0eee62171ddf09733723eea))
* **statusbar:** polish display-only popups (any-key close, drop inline title) ([#185](https://github.com/crevissepartners/projmux/issues/185)) ([95f48ec](https://github.com/crevissepartners/projmux/commit/95f48ecca2321b6409d384ba9a24fd29661a3b5e))


### Bug Fixes

* ack notify clicks for missing targets ([#197](https://github.com/crevissepartners/projmux/issues/197)) ([c2130ae](https://github.com/crevissepartners/projmux/commit/c2130ae4869b0b6b38aefb45afe7ed153b4a183c))
* add project session-state policy controls ([#247](https://github.com/crevissepartners/projmux/issues/247)) ([3dab118](https://github.com/crevissepartners/projmux/commit/3dab118d30481a8135cf5e70ac16446e87e2efd3))
* **ai:** append Codex hooks after config ([a855c03](https://github.com/crevissepartners/projmux/commit/a855c03265647c7599814ab1e0e4f210db75acfb))
* **ai:** catalog agent hook events ([#238](https://github.com/crevissepartners/projmux/issues/238)) ([4ee7bde](https://github.com/crevissepartners/projmux/commit/4ee7bde4ac008d1e0ca363c0022275d791c691f0))
* **ai:** make Codex hooks the default integration ([#246](https://github.com/crevissepartners/projmux/issues/246)) ([64dc1cd](https://github.com/crevissepartners/projmux/commit/64dc1cd718b9bd4fc514fe1e0a351453ffb2679b))
* **ai:** parse tmux escaped bell fields ([#243](https://github.com/crevissepartners/projmux/issues/243)) ([eef4c04](https://github.com/crevissepartners/projmux/commit/eef4c044b653c4737b645c1664b6e130fbd4bfde))
* **ai:** use Codex inline hook schema ([#232](https://github.com/crevissepartners/projmux/issues/232)) ([3d7d301](https://github.com/crevissepartners/projmux/commit/3d7d301b8264c05974b3357e2dc32d2a620fcb4a))
* **ai:** use pane id for tmux bell hook ([#245](https://github.com/crevissepartners/projmux/issues/245)) ([83cb426](https://github.com/crevissepartners/projmux/commit/83cb4269ae6cf7511f8ab130fb796bce1260df78))
* clarify shell startup picker surface ([#239](https://github.com/crevissepartners/projmux/issues/239)) ([305eead](https://github.com/crevissepartners/projmux/commit/305eead29125b164b86795f151e253356939ab43))
* classify unresolved focus ids as target gone ([#199](https://github.com/crevissepartners/projmux/issues/199)) ([6d4b2f1](https://github.com/crevissepartners/projmux/commit/6d4b2f13aee0ba4194a458598d77c343c37dcd5d))
* copy notification commands from details ([#244](https://github.com/crevissepartners/projmux/issues/244)) ([ae2ddd8](https://github.com/crevissepartners/projmux/commit/ae2ddd884e6d64c61c0640660146b1f360e62afa))
* **hooks:** ignore temp root project markers ([#203](https://github.com/crevissepartners/projmux/issues/203)) ([92fa2b1](https://github.com/crevissepartners/projmux/commit/92fa2b1ddee743b89fd5e890d48fe8805a9f5482))
* move project startup selection into sidebar ([9f8ee19](https://github.com/crevissepartners/projmux/commit/9f8ee19202bb2807b6d220184dfcff2c6e876767))
* **notify:** route focus to origin client ([#235](https://github.com/crevissepartners/projmux/issues/235)) ([022b058](https://github.com/crevissepartners/projmux/commit/022b05897b530e553be81e7bfaa7f3c60c3be02e))
* **picker:** reset titlebar frame border styling ([#189](https://github.com/crevissepartners/projmux/issues/189)) ([abe330f](https://github.com/crevissepartners/projmux/commit/abe330f0f45c700ebf8207ca00f9a575b998b6f1))
* preserve ai topic during hook ingest ([#255](https://github.com/crevissepartners/projmux/issues/255)) ([692592a](https://github.com/crevissepartners/projmux/commit/692592ac5002e5ae77f51239bb3774244723a3df))
* preserve statusbar popup client ([#252](https://github.com/crevissepartners/projmux/issues/252)) ([71aa6c6](https://github.com/crevissepartners/projmux/commit/71aa6c6e5ddd8396f6fd5662b0799c68983510d1))
* route project open through startup picker ([#237](https://github.com/crevissepartners/projmux/issues/237)) ([4b194f4](https://github.com/crevissepartners/projmux/commit/4b194f454161523362a52bda426d0197b927fda3))
* separate settings views from actions ([#248](https://github.com/crevissepartners/projmux/issues/248)) ([946fed9](https://github.com/crevissepartners/projmux/commit/946fed9f7ac6064a66949ff07ee9dcd75b90006c))
* **session-state:** complete project restore slice ([#234](https://github.com/crevissepartners/projmux/issues/234)) ([031ac30](https://github.com/crevissepartners/projmux/commit/031ac309e29920e0f86687061669fbad5712fc7d))
* **session-state:** label restore gate as startup picker ([#225](https://github.com/crevissepartners/projmux/issues/225)) ([d214d4d](https://github.com/crevissepartners/projmux/commit/d214d4d01cdc60a450fe69137ae453eb8db69867))
* **settings:** restore view-first IA ([#193](https://github.com/crevissepartners/projmux/issues/193)) ([01be152](https://github.com/crevissepartners/projmux/commit/01be152e9d99e8886aea78b2b8760895ac07b6c7))
* **shell:** gate fresh project startup on picker ([#224](https://github.com/crevissepartners/projmux/issues/224)) ([9319508](https://github.com/crevissepartners/projmux/commit/9319508fd7b2f8318ace72160e20354cf6e51034))
* **shell:** target project session by default ([#221](https://github.com/crevissepartners/projmux/issues/221)) ([abbe86c](https://github.com/crevissepartners/projmux/commit/abbe86c760edb9014b031ac7a54cf5890d4506c5))
* show sidebar trust as popup ([#251](https://github.com/crevissepartners/projmux/issues/251)) ([91cc8cb](https://github.com/crevissepartners/projmux/commit/91cc8cb6a53ad190c4b3cd926f73092bbdd5baad))
* show sidebar trust prompt inline ([#250](https://github.com/crevissepartners/projmux/issues/250)) ([0473d15](https://github.com/crevissepartners/projmux/commit/0473d155644658bd9cee2022cc28dab4f35944f0))
* simplify notification and session state controls ([#249](https://github.com/crevissepartners/projmux/issues/249)) ([d061a2d](https://github.com/crevissepartners/projmux/commit/d061a2d4b13bb1464122249f6205922fd347707f))
* **statusbar:** wrap display-only popups in native picker frame chrome ([#187](https://github.com/crevissepartners/projmux/issues/187)) ([f1ff4ae](https://github.com/crevissepartners/projmux/commit/f1ff4aef08f7b5bb76766af8986a4868e66c5e1c))
* **switch:** open empty session when project trust is denied ([#256](https://github.com/crevissepartners/projmux/issues/256)) ([eac8271](https://github.com/crevissepartners/projmux/commit/eac82716b4a8cc8929bd6d72642b92df4a2e58fe))
* target client when opening sidebar project ([#254](https://github.com/crevissepartners/projmux/issues/254)) ([61e369a](https://github.com/crevissepartners/projmux/commit/61e369a4220795b596b7aa4b40a78c9d496df23b))

## [0.5.3](https://github.com/crevissepartners/projmux/compare/v0.5.2...v0.5.3) (2026-05-11)


### Bug Fixes

* **osfocus:** setsid bash subprocess so wt.exe survives parent exit ([#183](https://github.com/crevissepartners/projmux/issues/183)) ([55c1f69](https://github.com/crevissepartners/projmux/commit/55c1f69c168973f05f4c595f57de6692cea9b9bd))

## [0.5.2](https://github.com/crevissepartners/projmux/compare/v0.5.1...v0.5.2) (2026-05-11)


### Features

* **notify:** 3-way desktop notification mode (none/notify/raise) + Defender-safe shortcut + on-push auto-raise ([#180](https://github.com/crevissepartners/projmux/issues/180)) ([e960456](https://github.com/crevissepartners/projmux/commit/e960456ae8974a720a7c3fde72307f02c13ce481))
* **notify:** desktop notification on/off toggle + AppName branding ([#175](https://github.com/crevissepartners/projmux/issues/175)) ([5254882](https://github.com/crevissepartners/projmux/commit/52548826b323f577656ebb1766e87ce2f17dd487))
* **notify:** Toast click → projmux focus via projmux:// URI (Tier 1.5, Windows scope) ([#178](https://github.com/crevissepartners/projmux/issues/178)) ([64e83f2](https://github.com/crevissepartners/projmux/commit/64e83f226f967c97592eea1ecd695768eda830b7))
* **osfocus:** tier-1 adapter for Windows Terminal × WSL → Windows ([#177](https://github.com/crevissepartners/projmux/issues/177)) ([a7ed6d2](https://github.com/crevissepartners/projmux/commit/a7ed6d210f7d5cc65da3951416c8cde3ce28f941))


### Bug Fixes

* **notify:** correct projmux:// registry command to bypass zsh shell ([#179](https://github.com/crevissepartners/projmux/issues/179)) ([451e38f](https://github.com/crevissepartners/projmux/commit/451e38fe41be6bca7bf0ef62f4d4cd2e1df2ff90))
* **notify:** use client-visible check for auto-ack, not pane_active ([#172](https://github.com/crevissepartners/projmux/issues/172)) ([4c5fd55](https://github.com/crevissepartners/projmux/commit/4c5fd55f612b83df002d96a89aaf657de338e8b7))
* **osfocus:** remove racing goroutine wrap in Focus so wt.exe actually spawns ([2321527](https://github.com/crevissepartners/projmux/commit/2321527c52f2ab91a2c7e667104ab2d32f88bb09))
* **osfocus:** remove racing goroutine wrap so wt.exe actually spawns ([#181](https://github.com/crevissepartners/projmux/issues/181)) ([2321527](https://github.com/crevissepartners/projmux/commit/2321527c52f2ab91a2c7e667104ab2d32f88bb09))
* **osfocus:** wrap wt.exe spawn through bash -c for WSL foreground rights ([#182](https://github.com/crevissepartners/projmux/issues/182)) ([608de42](https://github.com/crevissepartners/projmux/commit/608de42c374941092c7ab1783b5d4aa01f8ad33e))

## [0.5.1](https://github.com/crevissepartners/projmux/compare/v0.5.0...v0.5.1) (2026-05-11)


### Features

* add stale/gone notify state badges ([#170](https://github.com/crevissepartners/projmux/issues/170)) ([02baedd](https://github.com/crevissepartners/projmux/commit/02baedd19ecd0a4278f712a6cda3ef93b17111ab))

## [0.5.0](https://github.com/crevissepartners/projmux/compare/v0.4.10...v0.5.0) (2026-05-11)


### ⚠ BREAKING CHANGES

* file-form lifecycle hook (`pre-create`/`post-create`/`pane-startup`/`post-attach`) 이 더 이상 실행되지 않는다. 자동 마이그레이션이 한 줄짜리 script 만 declarative 로 옮기며, multi-line 과 symlink 는 silent stop 위험이 있어 Settings UI 에 legacy 행을 표시한다. 복잡한 명령은 `run = "bash -c '...'"` 또는 외부 스크립트 호출 (`run = "./scripts/foo.sh"`) 으로 표현.

### Features

* add project config form editor ([#158](https://github.com/crevissepartners/projmux/issues/158)) ([1a64043](https://github.com/crevissepartners/projmux/commit/1a64043ce17242441ace4bc6c9526dad6b100089))
* add projmux hook cli surface ([#167](https://github.com/crevissepartners/projmux/issues/167)) ([1dd9fdd](https://github.com/crevissepartners/projmux/commit/1dd9fddb328d07784ea410db005f5e2212e84321))
* add session snapshot replay ([#156](https://github.com/crevissepartners/projmux/issues/156)) ([85a189a](https://github.com/crevissepartners/projmux/commit/85a189a71b33984cc4e44834a7c71700a286cbeb))
* add session snapshot store ([#154](https://github.com/crevissepartners/projmux/issues/154)) ([9a6b9ea](https://github.com/crevissepartners/projmux/commit/9a6b9eaacb99b043662ba30a6b375fe12d351784))
* add settings axis metadata ([#152](https://github.com/crevissepartners/projmux/issues/152)) ([788e4a1](https://github.com/crevissepartners/projmux/commit/788e4a1ebd5b20e3b130f76267459ec56492617d))
* add settings chip click and alt-shift chord ([#163](https://github.com/crevissepartners/projmux/issues/163)) ([ce3441f](https://github.com/crevissepartners/projmux/commit/ce3441fa2757f99aae0ec312d37107630610a843))
* add settings effective merge view ([#162](https://github.com/crevissepartners/projmux/issues/162)) ([f52d3de](https://github.com/crevissepartners/projmux/commit/f52d3def92734df98a1b35a8fe6a05bfcc5248ec))
* add settings global project tabs ([#155](https://github.com/crevissepartners/projmux/issues/155)) ([e562d89](https://github.com/crevissepartners/projmux/commit/e562d892f7b9ccb556eb029b95dff5652c9b5f01))
* add settings hooks read-only page ([#157](https://github.com/crevissepartners/projmux/issues/157)) ([28851d9](https://github.com/crevissepartners/projmux/commit/28851d9da8a0cf7b45c0067a93bb4da2692dd541))
* align alt-shift-arrow chord with xterm standard ([8db9e41](https://github.com/crevissepartners/projmux/commit/8db9e4198c2c5839cb9d16cac979f56b3dedac18))
* align alt-shift-arrow chord with xterm standard (Settings 2.8) ([#169](https://github.com/crevissepartners/projmux/issues/169)) ([8db9e41](https://github.com/crevissepartners/projmux/commit/8db9e4198c2c5839cb9d16cac979f56b3dedac18))
* complete hook maker authoring ui ([#160](https://github.com/crevissepartners/projmux/issues/160)) ([5a61afe](https://github.com/crevissepartners/projmux/commit/5a61afee8529180e4e9db15ed7e1e91327412281))
* drop redundant project context header and info rows ([#168](https://github.com/crevissepartners/projmux/issues/168)) ([2e08632](https://github.com/crevissepartners/projmux/commit/2e08632beded4248606d91693f44c42d92c7d796))
* drop script hook runner for declarative-only ([#164](https://github.com/crevissepartners/projmux/issues/164)) ([dd2803f](https://github.com/crevissepartners/projmux/commit/dd2803f720c30fd07cb97eff0be5c5724bba015f))
* extend effective merge view with hook entries ([#165](https://github.com/crevissepartners/projmux/issues/165)) ([8b2a4af](https://github.com/crevissepartners/projmux/commit/8b2a4afbbfa89211a5b7d1349f3ba300274bad08))
* integrate trust badge into project settings tab ([#166](https://github.com/crevissepartners/projmux/issues/166)) ([cdeee0d](https://github.com/crevissepartners/projmux/commit/cdeee0d9623366801efdc2827c8537ea64a0b2b7))
* restore Claude session state panes ([#159](https://github.com/crevissepartners/projmux/issues/159)) ([d04f2ec](https://github.com/crevissepartners/projmux/commit/d04f2ec3d9a0ce2517a782f597d3471bee052668))
* ship settings tab chips and alt-arrow chord ([#161](https://github.com/crevissepartners/projmux/issues/161)) ([3fb3257](https://github.com/crevissepartners/projmux/commit/3fb32574c0dabd60b776d2609986ff168e7ed075))

## [0.4.10](https://github.com/crevissepartners/projmux/compare/v0.4.9...v0.4.10) (2026-05-10)


### Features

* add lifecycle hook events ([#141](https://github.com/crevissepartners/projmux/issues/141)) ([7fa02e4](https://github.com/crevissepartners/projmux/commit/7fa02e435b7c6bef1b1b515baf5a6c73e9d164e6))
* gate project hooks on trust ([#139](https://github.com/crevissepartners/projmux/issues/139)) ([fa38041](https://github.com/crevissepartners/projmux/commit/fa3804104554307f074d65fa631090e977ffbec2))
* **keybindings:** add labs diagnostic flow ([#143](https://github.com/crevissepartners/projmux/issues/143)) ([9329b46](https://github.com/crevissepartners/projmux/commit/9329b468be93d62b501cb238675b720bc66fbf7d))
* **keybindings:** confirm lab plain overrides ([#144](https://github.com/crevissepartners/projmux/issues/144)) ([2d5a4cb](https://github.com/crevissepartners/projmux/commit/2d5a4cb15df994732039855702a2f8e0d82ae81c))
* **keybindings:** edit keymap in settings ([#140](https://github.com/crevissepartners/projmux/issues/140)) ([695db83](https://github.com/crevissepartners/projmux/commit/695db83d9925a959c1f4945b62d898628c098d29))
* **keybindings:** support user keymap file ([#137](https://github.com/crevissepartners/projmux/issues/137)) ([218335a](https://github.com/crevissepartners/projmux/commit/218335a9cfe31d4de502d83177a26005e6eb6ce3))
* load declarative project hook config ([#146](https://github.com/crevissepartners/projmux/issues/146)) ([c6338eb](https://github.com/crevissepartners/projmux/commit/c6338ebb819bb5367f8404d0ae2980ca0658be63))
* render statusbar usage HUD popup ([#147](https://github.com/crevissepartners/projmux/issues/147)) ([028a81b](https://github.com/crevissepartners/projmux/commit/028a81b3e7664472a930cd84bd0630f057eca354))
* **shell:** show first-run bootstrap welcome ([#133](https://github.com/crevissepartners/projmux/issues/133)) ([c71b00c](https://github.com/crevissepartners/projmux/commit/c71b00c82e02ace3bfc4e4c1d75cc8d8a0a727f7))
* **statusbar:** add settings click target ([#134](https://github.com/crevissepartners/projmux/issues/134)) ([2c3250c](https://github.com/crevissepartners/projmux/commit/2c3250c3abb171eb8e094210a54bd2abaf227424))


### Bug Fixes

* align popup content styling ([#151](https://github.com/crevissepartners/projmux/issues/151)) ([d8a0c3c](https://github.com/crevissepartners/projmux/commit/d8a0c3cda02a10ef88ed9e74edfffa85a97d087a))
* avoid nested statusbar popup frames ([#148](https://github.com/crevissepartners/projmux/issues/148)) ([20003fe](https://github.com/crevissepartners/projmux/commit/20003fe2e283127bad9a1a95d0f1a915c5cc134a))
* copy statusbar cwd to system clipboard ([#142](https://github.com/crevissepartners/projmux/issues/142)) ([3b24bcb](https://github.com/crevissepartners/projmux/commit/3b24bcb60d02239a5a78dba74baadeeb2ab2955b))
* hand off sidebar hook trust to wide popup ([#150](https://github.com/crevissepartners/projmux/issues/150)) ([ffc0104](https://github.com/crevissepartners/projmux/commit/ffc010444511ff698fa0d78df120ffbf01079bb1))
* make statusbar cwd popup display-only ([#145](https://github.com/crevissepartners/projmux/issues/145)) ([4ebdb12](https://github.com/crevissepartners/projmux/commit/4ebdb1251e1f200ffa57ae7e2caeb75986a5c476))
* normalize native picker frame chrome ([#138](https://github.com/crevissepartners/projmux/issues/138)) ([837714d](https://github.com/crevissepartners/projmux/commit/837714d8d3ead8ce8aa8338064de2bd270b3a0cb))
* **picker:** retire fzf dependency ([#128](https://github.com/crevissepartners/projmux/issues/128)) ([50e71ee](https://github.com/crevissepartners/projmux/commit/50e71eef0d0494d5697545718e18ec566d51e728))
* **picker:** wrap native arrow navigation ([#131](https://github.com/crevissepartners/projmux/issues/131)) ([9dc69fd](https://github.com/crevissepartners/projmux/commit/9dc69fdf660a95eb9d660e2e5ddefa79833c319f))
* show hook trust prompt in wide popup ([#149](https://github.com/crevissepartners/projmux/issues/149)) ([464f21e](https://github.com/crevissepartners/projmux/commit/464f21e5316be43bfb8fafbe681afc2a16bd1dac))

## [0.4.9](https://github.com/crevissepartners/projmux/compare/v0.4.8...v0.4.9) (2026-05-10)


### Bug Fixes

* **picker:** align multiline gap separators ([#127](https://github.com/crevissepartners/projmux/issues/127)) ([1053e8d](https://github.com/crevissepartners/projmux/commit/1053e8d8b69313c923d8c99c8b562aea90c36bdf))
* **picker:** keep multiline partial gap rows ([#125](https://github.com/crevissepartners/projmux/issues/125)) ([9b740e5](https://github.com/crevissepartners/projmux/commit/9b740e53544ef127e61d652d0783305da4406672))

## [0.4.8](https://github.com/crevissepartners/projmux/compare/v0.4.7...v0.4.8) (2026-05-10)


### Bug Fixes

* **ai:** stabilize native launch picker order ([#122](https://github.com/crevissepartners/projmux/issues/122)) ([68fc036](https://github.com/crevissepartners/projmux/commit/68fc036b210e01f75d2253c0f0a871af3c9be7c2))
* **picker:** distinguish native titlebar chrome ([#116](https://github.com/crevissepartners/projmux/issues/116)) ([6ea8c0a](https://github.com/crevissepartners/projmux/commit/6ea8c0a9fadfd3c2d4b1752f9e2f8b065ab5a978))
* **picker:** follow native mouse drag selection ([#120](https://github.com/crevissepartners/projmux/issues/120)) ([a20406e](https://github.com/crevissepartners/projmux/commit/a20406eff4584345f0bf5e847bc453e09a82a8cd))
* **picker:** move settings descriptions into titles ([#123](https://github.com/crevissepartners/projmux/issues/123)) ([5175b85](https://github.com/crevissepartners/projmux/commit/5175b85b835765ab479fbc401aca5a31dafbbced))
* **picker:** neutralize native titlebar accent ([#118](https://github.com/crevissepartners/projmux/issues/118)) ([fe66cb3](https://github.com/crevissepartners/projmux/commit/fe66cb32870dd2ec5616e639ae0d783a6517789e))
* **picker:** refine native sidebar chrome and keys ([#119](https://github.com/crevissepartners/projmux/issues/119)) ([e5d89c6](https://github.com/crevissepartners/projmux/commit/e5d89c6c7dd7ec11a71f88c6dee0a4ae3f045029))
* **picker:** separate native title from search ([#117](https://github.com/crevissepartners/projmux/issues/117)) ([e45ce8b](https://github.com/crevissepartners/projmux/commit/e45ce8b67b95540f3200aef647a5870144a6ff91))
* **picker:** trigger native mouse clicks on release ([#114](https://github.com/crevissepartners/projmux/issues/114)) ([3ba6d80](https://github.com/crevissepartners/projmux/commit/3ba6d8032a70bc3ee9e88c3a9ea904ed1ff66b57))
* **settings:** nest project picker list actions ([#124](https://github.com/crevissepartners/projmux/issues/124)) ([a1526c2](https://github.com/crevissepartners/projmux/commit/a1526c2b2350a2e0dcd62c15b7cb4148e2e9d7df))
* **settings:** promote picker context to native titles ([#121](https://github.com/crevissepartners/projmux/issues/121)) ([12ca31f](https://github.com/crevissepartners/projmux/commit/12ca31f103faaecf050834f3ad0c7ea04db82e74))

## [0.4.7](https://github.com/crevissepartners/projmux/compare/v0.4.6...v0.4.7) (2026-05-10)


### Features

* **picker:** add experimental native picker engine ([#98](https://github.com/crevissepartners/projmux/issues/98)) ([c49aa68](https://github.com/crevissepartners/projmux/commit/c49aa68cc05fdde59f387ea0938f7b531fe23ba6))
* **picker:** make native picker default ([#113](https://github.com/crevissepartners/projmux/issues/113)) ([5609d1e](https://github.com/crevissepartners/projmux/commit/5609d1e47a5ad54b2eb3fe8b9d008f0d0120b958))


### Bug Fixes

* **notify:** decorate sidebar popup title ([#104](https://github.com/crevissepartners/projmux/issues/104)) ([b19ec03](https://github.com/crevissepartners/projmux/commit/b19ec03c8a5ffa686234834373a49cf71d318484))
* **notify:** make sidebar navigation-only ([#100](https://github.com/crevissepartners/projmux/issues/100)) ([11ce5d3](https://github.com/crevissepartners/projmux/commit/11ce5d38c44fd4e0044e4bde6fcd9a46282faafc))
* **picker:** align native metadata indent ([#108](https://github.com/crevissepartners/projmux/issues/108)) ([0b55df8](https://github.com/crevissepartners/projmux/commit/0b55df8b8c4fb3f2436048a926b47fdbc494cb31))
* **picker:** keep sidebars off statusbar ([#111](https://github.com/crevissepartners/projmux/issues/111)) ([320e023](https://github.com/crevissepartners/projmux/commit/320e0231987c853eb4c8decce48aa093366e92a3))
* **picker:** polish native switch preview ([#106](https://github.com/crevissepartners/projmux/issues/106)) ([5fa3827](https://github.com/crevissepartners/projmux/commit/5fa3827368d06a277f1883ae828740234d2c83c8))
* **picker:** refine native sidebar chrome ([#109](https://github.com/crevissepartners/projmux/issues/109)) ([aaea6ee](https://github.com/crevissepartners/projmux/commit/aaea6ee13c54ad8cbdb619d4e670295020d13a79))
* **picker:** stabilize native preview chrome ([#110](https://github.com/crevissepartners/projmux/issues/110)) ([dce6bbf](https://github.com/crevissepartners/projmux/commit/dce6bbff55d4790e2e1881ab0e07935610912c94))
* **picker:** stabilize native switch viewport ([#107](https://github.com/crevissepartners/projmux/issues/107)) ([77d91c3](https://github.com/crevissepartners/projmux/commit/77d91c3f828913f74f53542ea777fbac009c844a))
* **picker:** tune sidebar geometry ([#112](https://github.com/crevissepartners/projmux/issues/112)) ([36aeda9](https://github.com/crevissepartners/projmux/commit/36aeda9863fc2cd19d907af70c50f9d6b90dd05d))
* **statusbar:** refine notify and git decorations ([#105](https://github.com/crevissepartners/projmux/issues/105)) ([b46e386](https://github.com/crevissepartners/projmux/commit/b46e3869ba30a8fe0ead9b57290b7dfe1f4a59af))

## [0.4.6](https://github.com/crevissepartners/projmux/compare/v0.4.5...v0.4.6) (2026-05-08)


### Features

* configure statusbar decorations ([#89](https://github.com/crevissepartners/projmux/issues/89)) ([13cb7ff](https://github.com/crevissepartners/projmux/commit/13cb7ffaa12957ace98102eaf23d179fd2807e38))
* **notify:** add contextual sidebar badges ([#82](https://github.com/crevissepartners/projmux/issues/82)) ([8297385](https://github.com/crevissepartners/projmux/commit/8297385597615e5182452ac95a2d0755ca33c4ad))
* **notify:** add strict queue sidebar ([#75](https://github.com/crevissepartners/projmux/issues/75)) ([989353d](https://github.com/crevissepartners/projmux/commit/989353d871da6651e282ed095d82cfb8d9aaa3fb))


### Bug Fixes

* **notify:** anchor sidebar to client right ([#78](https://github.com/crevissepartners/projmux/issues/78)) ([af87386](https://github.com/crevissepartners/projmux/commit/af8738611d70a19d546f14bd3f8598900885c4aa))
* **notify:** let sidebar close on alt-2 ([#81](https://github.com/crevissepartners/projmux/issues/81)) ([f3cd46d](https://github.com/crevissepartners/projmux/commit/f3cd46d225d8acd3cc5c892d627b85189ca10f61))
* **notify:** render compact HUD as notification block ([7b3b858](https://github.com/crevissepartners/projmux/commit/7b3b85848fac6dd434887e93796cfe1767408371))
* **notify:** restore sidebar toggle ([#79](https://github.com/crevissepartners/projmux/issues/79)) ([95a03ac](https://github.com/crevissepartners/projmux/commit/95a03ac58fa7842c4cc00ea05a028032b4c0d493))
* **notify:** target sidebar popup by client ([#80](https://github.com/crevissepartners/projmux/issues/80)) ([2f7e96e](https://github.com/crevissepartners/projmux/commit/2f7e96e57bea37f6aaef92b7253bfffa9e9c8dfe))
* **notify:** use outline status badges ([e33dbcb](https://github.com/crevissepartners/projmux/commit/e33dbcb99cb0cab4c529b3ef16292d4ba19fa4dd))
* polish statusbar popups ([#88](https://github.com/crevissepartners/projmux/issues/88)) ([0333af0](https://github.com/crevissepartners/projmux/commit/0333af0975886da9899130e3d44a2eb61cdb6237))
* refine notify focus UI ([#90](https://github.com/crevissepartners/projmux/issues/90)) ([14222c0](https://github.com/crevissepartners/projmux/commit/14222c095087fe3e3ac9c5471aec6dced45f6586))
* render notify sidebar cards ([#86](https://github.com/crevissepartners/projmux/issues/86)) ([fb1b48c](https://github.com/crevissepartners/projmux/commit/fb1b48c05593c0bb452cd2767b554504c9090273))
* require fzf 0.65 ([#87](https://github.com/crevissepartners/projmux/issues/87)) ([73f86ce](https://github.com/crevissepartners/projmux/commit/73f86ce08f13c1666cbd1e86d0e8a416bd6a5451))
* restore notify agent badges ([#91](https://github.com/crevissepartners/projmux/issues/91)) ([0dc8894](https://github.com/crevissepartners/projmux/commit/0dc8894f8bd2da3f8911a31229fc75aaae71b6e3))
* start shell on home session ([#93](https://github.com/crevissepartners/projmux/issues/93)) ([9fc2fb9](https://github.com/crevissepartners/projmux/commit/9fc2fb941f405a8db18b95a832f9f95cbff890f4))
* **statusbar:** clarify labels and notify sidebar ([#77](https://github.com/crevissepartners/projmux/issues/77)) ([6372ced](https://github.com/crevissepartners/projmux/commit/6372ced1986ce77b402e160d03ddddf4cc3e99a8))
* **statusbar:** open project sidebar from session badge ([#83](https://github.com/crevissepartners/projmux/issues/83)) ([2fc6525](https://github.com/crevissepartners/projmux/commit/2fc65256ed64e97b25f2822ba0ddd14ba8c361b6))

## [0.4.5](https://github.com/crevissepartners/projmux/compare/v0.4.4...v0.4.5) (2026-05-08)


### Features

* **notify:** explain live attention and focus dispatch state ([#71](https://github.com/crevissepartners/projmux/issues/71)) ([612ab76](https://github.com/crevissepartners/projmux/commit/612ab76a4f183f49d4daa36cf3a89e49bd618fa8))
* **picker:** add backend-neutral picker contract ([#72](https://github.com/crevissepartners/projmux/issues/72)) ([77a3a9f](https://github.com/crevissepartners/projmux/commit/77a3a9faf3ce3b63c74a8b58a623b94a7950065d))
* **settings:** add project root management UI ([#68](https://github.com/crevissepartners/projmux/issues/68)) ([0903881](https://github.com/crevissepartners/projmux/commit/0903881d8a011a57ed16166a221ed557dc0f26c4))


### Bug Fixes

* **settings:** prefill project root prompt when unconfigured ([#70](https://github.com/crevissepartners/projmux/issues/70)) ([59b7a0d](https://github.com/crevissepartners/projmux/commit/59b7a0d90d63b5a95e793401893d318cdc83f056))

## [0.4.4](https://github.com/crevissepartners/projmux/compare/v0.4.3...v0.4.4) (2026-05-08)


### Features

* complete roadmap polish ([#59](https://github.com/crevissepartners/projmux/issues/59)) ([504921e](https://github.com/crevissepartners/projmux/commit/504921e1ce23cc6f161bf09c3dd65e9b85857aad))
* improve statusbar click ux ([#63](https://github.com/crevissepartners/projmux/issues/63)) ([b6d8a3a](https://github.com/crevissepartners/projmux/commit/b6d8a3aa2a2e91d944eed3158052b6e0ebea7b5d))
* support bash shell config ([#67](https://github.com/crevissepartners/projmux/issues/67)) ([e146d36](https://github.com/crevissepartners/projmux/commit/e146d36f23a83fcde24cf9a2988e077b8ba89fa4))


### Bug Fixes

* depersonalize project root defaults ([#65](https://github.com/crevissepartners/projmux/issues/65)) ([206a14f](https://github.com/crevissepartners/projmux/commit/206a14f37f62b801ef99b900b72a032df391355c))
* require enter to close usage hud popup ([#64](https://github.com/crevissepartners/projmux/issues/64)) ([8a8b915](https://github.com/crevissepartners/projmux/commit/8a8b915fa84da3d58d1b2f7ff25820e8ee8082a1))

## [0.4.3](https://github.com/crevissepartners/projmux/compare/v0.4.2...v0.4.3) (2026-05-06)


### Features

* prompt for updates on shell startup ([#57](https://github.com/crevissepartners/projmux/issues/57)) ([c3bd949](https://github.com/crevissepartners/projmux/commit/c3bd94925c1847819da083a131d416c5b9812fd7))

## [0.4.2](https://github.com/crevissepartners/projmux/compare/v0.4.1...v0.4.2) (2026-05-06)


### Bug Fixes

* reject go upgrade for npm installs ([#55](https://github.com/crevissepartners/projmux/issues/55)) ([223eed1](https://github.com/crevissepartners/projmux/commit/223eed12cf22ebfc3cfe09a7469369e423d84fc7))

## [0.4.1](https://github.com/crevissepartners/projmux/compare/v0.4.0...v0.4.1) (2026-05-06)


### Features

* add npm binary package scaffold ([#47](https://github.com/crevissepartners/projmux/issues/47)) ([71252e3](https://github.com/crevissepartners/projmux/commit/71252e33bcafc31526af69d6d0a561ac6cfff01a))
* add update status check ([#44](https://github.com/crevissepartners/projmux/issues/44)) ([b32317a](https://github.com/crevissepartners/projmux/commit/b32317a08ec985b62fb6efc5f2c26be671b94c30))
* apply installer updates ([#49](https://github.com/crevissepartners/projmux/issues/49)) ([fb5a797](https://github.com/crevissepartners/projmux/commit/fb5a7971f6ad1a8de481230efbde13fd6eea038e))
* install missing doctor deps ([#50](https://github.com/crevissepartners/projmux/issues/50)) ([bfe431d](https://github.com/crevissepartners/projmux/commit/bfe431d32d8c74ae8c1194ee0f62d9446f6914ba))
* show updates in settings ([#46](https://github.com/crevissepartners/projmux/issues/46)) ([da1ebb7](https://github.com/crevissepartners/projmux/commit/da1ebb75e1d220cbf526883fcbacd808446a76ab))
* update from GitHub releases ([#51](https://github.com/crevissepartners/projmux/issues/51)) ([acea5eb](https://github.com/crevissepartners/projmux/commit/acea5ebb978092ce1a8ceff29d4fb3f5588c6bc3))


### Bug Fixes

* include release installer update guidance ([#52](https://github.com/crevissepartners/projmux/issues/52)) ([525698f](https://github.com/crevissepartners/projmux/commit/525698fe86709a74c0f2e2f1d1b377fd2724d218))
* keep update tests release-safe ([#54](https://github.com/crevissepartners/projmux/issues/54)) ([560375f](https://github.com/crevissepartners/projmux/commit/560375f8701ec357db459eefcb1760185eadad82))

## [0.4.0](https://github.com/crevissepartners/projmux/compare/v0.3.0...v0.4.0) (2026-05-06)


### ⚠ BREAKING CHANGES

* rename PROJDIR env to PROJMUX_PROJDIR and support multi-path ([#12](https://github.com/crevissepartners/projmux/issues/12))

### Features

* **doctor:** add projmux doctor for runtime dep diagnostics ([#19](https://github.com/crevissepartners/projmux/issues/19)) ([78a0376](https://github.com/crevissepartners/projmux/commit/78a0376462d18a8f308c3b4299f39e5cd80baff6))
* **doctor:** enforce minimum tmux 3.4 and fzf 0.55 with [stale] status ([#20](https://github.com/crevissepartners/projmux/issues/20)) ([2bc3b0f](https://github.com/crevissepartners/projmux/commit/2bc3b0f379a0d774e34b97264a1c9fc2a1fe9cac))
* **focus:** unified focus dispatch core (projmux focus) ([#23](https://github.com/crevissepartners/projmux/issues/23)) ([740d175](https://github.com/crevissepartners/projmux/commit/740d175267129349f5b11ef674f649a9bedee1fe))
* **hooks:** add post-create hook for tmux sessions ([#10](https://github.com/crevissepartners/projmux/issues/10)) ([6d3baf6](https://github.com/crevissepartners/projmux/commit/6d3baf60a89cefc1b8103d0f2615ac325d22cc67))
* **init:** add `projmux init` to auto-merge keybindings (Ghostty first) ([6ba3f7a](https://github.com/crevissepartners/projmux/commit/6ba3f7a7604d2705291ba0034c0fcb4190d39219))
* **init:** add projmux init to auto-merge keybindings (Ghostty first) ([#14](https://github.com/crevissepartners/projmux/issues/14)) ([6ba3f7a](https://github.com/crevissepartners/projmux/commit/6ba3f7a7604d2705291ba0034c0fcb4190d39219))
* **init:** add Windows Terminal adapter (WSL + native) ([#15](https://github.com/crevissepartners/projmux/issues/15)) ([fca004d](https://github.com/crevissepartners/projmux/commit/fca004d27ceae8d2ff783bca341277c30c751fa0))
* **init:** handle Ghostty config/config.ghostty paths and symlinks safely ([#16](https://github.com/crevissepartners/projmux/issues/16)) ([6ac5b76](https://github.com/crevissepartners/projmux/commit/6ac5b76512e5ac61fd1ee4ed041750eb93b063cb))
* **notify-producer:** push reply-ready into queue on attention transitions ([#29](https://github.com/crevissepartners/projmux/issues/29)) ([5fcd6bc](https://github.com/crevissepartners/projmux/commit/5fcd6bc93a4e17b5232a5f97a41a4ac0cd2780f3))
* **notify:** persistent notification queue (push/list/ack) ([#22](https://github.com/crevissepartners/projmux/issues/22)) ([d1a2af6](https://github.com/crevissepartners/projmux/commit/d1a2af69695019ce5c9c516baa334a42296bab12))
* **notify:** reconcile subcommand to back-fill queue from live pane state ([#32](https://github.com/crevissepartners/projmux/issues/32)) ([2853425](https://github.com/crevissepartners/projmux/commit/28534255b63ba69b4fce7d020658c4b2c4eb96a1))
* rename PROJDIR env to PROJMUX_PROJDIR and support multi-path ([#12](https://github.com/crevissepartners/projmux/issues/12)) ([20f6d41](https://github.com/crevissepartners/projmux/commit/20f6d417bc9a9d78d72fb74be8253b713ba03389))
* **setup:** add `projmux setup` to probe terminal key delivery ([f24815f](https://github.com/crevissepartners/projmux/commit/f24815f4f12f202f33dd2edb7a8a6fb7025f96ac))
* **setup:** add projmux setup to probe terminal key delivery ([#13](https://github.com/crevissepartners/projmux/issues/13)) ([f24815f](https://github.com/crevissepartners/projmux/commit/f24815f4f12f202f33dd2edb7a8a6fb7025f96ac))
* **status-notify:** HUD-style redesign with severity icon, agent block, age ([#34](https://github.com/crevissepartners/projmux/issues/34)) ([d74ca36](https://github.com/crevissepartners/projmux/commit/d74ca36fcc3e0980266f9936cd6a58897d5e0508))
* **status-notify:** HUD-style redesign with severity icon, agent block, age, and width tiers ([d74ca36](https://github.com/crevissepartners/projmux/commit/d74ca36fcc3e0980266f9936cd6a58897d5e0508))
* **status-notify:** render leading severity+agent as solid color badge ([#37](https://github.com/crevissepartners/projmux/issues/37)) ([b0f60a1](https://github.com/crevissepartners/projmux/commit/b0f60a18d4f4f0d562d9f314829252120c82edf9))
* **statusbar:** collapse to two-line layout (notify+usage split row) ([#27](https://github.com/crevissepartners/projmux/issues/27)) ([8a4acab](https://github.com/crevissepartners/projmux/commit/8a4acabed541c3e9d06e7bbb109a871481a371c9))
* **statusbar:** three-line clickable status bar ([#25](https://github.com/crevissepartners/projmux/issues/25)) ([76e0b1d](https://github.com/crevissepartners/projmux/commit/76e0b1d6ec4df8c2aad546130c8df8078366c24e))
* **usage/hud:** show Claude last-sync age, drop tilde markers ([#35](https://github.com/crevissepartners/projmux/issues/35)) ([937e2af](https://github.com/crevissepartners/projmux/commit/937e2affedd4f55db1f32c67b9cd1aa97b15a9fc))
* **usage/hud:** show last-sync age indicator for claude, drop ~ markers ([937e2af](https://github.com/crevissepartners/projmux/commit/937e2affedd4f55db1f32c67b9cd1aa97b15a9fc))
* **usage:** codex/claude usage tracker (5h + weekly) ([#24](https://github.com/crevissepartners/projmux/issues/24)) ([2eade85](https://github.com/crevissepartners/projmux/commit/2eade85ef541c9d6fb0c024e2a5e03d31b349412))
* **usage:** HUD bar layout + 30s auto-refresh ([#26](https://github.com/crevissepartners/projmux/issues/26)) ([26a07b4](https://github.com/crevissepartners/projmux/commit/26a07b407cf90aa8ba84f15f74cd94bab77b8b72))
* **usage:** replace local token counting with authoritative server-side data ([#28](https://github.com/crevissepartners/projmux/issues/28)) ([1d2740a](https://github.com/crevissepartners/projmux/commit/1d2740a39a1d8df09691fb8ff76b49067117b71c))


### Bug Fixes

* **statusbar:** ack notify entry after successful click-to-focus ([#33](https://github.com/crevissepartners/projmux/issues/33)) ([7bf3635](https://github.com/crevissepartners/projmux/commit/7bf36356c72cce86cfd69e53ea19fd38191f3c4c))
* **statusbar:** parse click flags in any order around positional ([#39](https://github.com/crevissepartners/projmux/issues/39)) ([0ccb84f](https://github.com/crevissepartners/projmux/commit/0ccb84ff4d3e00cab13ce600b13f32ee2f5320a6))
* **statusbar:** pass mouse-window so window-list click still switches tabs ([#38](https://github.com/crevissepartners/projmux/issues/38)) ([001eb93](https://github.com/crevissepartners/projmux/commit/001eb9374867d2476867ce94b80728ece00c76c6))
* **statusbar:** route window|&lt;idx&gt; range tokens to window-list handler ([#40](https://github.com/crevissepartners/projmux/issues/40)) ([7d7c134](https://github.com/crevissepartners/projmux/commit/7d7c13446c29529c983d6d67eefe45d9c29e5684))
* **statusbar:** short-circuit window-list clicks to native select-window ([#41](https://github.com/crevissepartners/projmux/issues/41)) ([863f79e](https://github.com/crevissepartners/projmux/commit/863f79ebf4eedb6125743120a626027f54533e27))
* **statusbar:** swallow focus exit codes — show toast instead of tmux error popup ([72d862a](https://github.com/crevissepartners/projmux/commit/72d862a153b16ec29a42777b3a7018dc72f8680e))
* **statusbar:** swallow focus exit codes — toast instead of tmux error popup ([#36](https://github.com/crevissepartners/projmux/issues/36)) ([72d862a](https://github.com/crevissepartners/projmux/commit/72d862a153b16ec29a42777b3a7018dc72f8680e))
* **statusbar:** use tmux block syntax for window-click if-shell to fix syntax error ([#42](https://github.com/crevissepartners/projmux/issues/42)) ([4149f69](https://github.com/crevissepartners/projmux/commit/4149f6960d88058f2ea6cde69e4dd16c912f40f4))
* **switch:** wire sidebar focus binding to switch sessions on navigation ([#18](https://github.com/crevissepartners/projmux/issues/18)) ([cfcf34a](https://github.com/crevissepartners/projmux/commit/cfcf34a39cf1358f3c6345956a687c672f89ef79))
* **usage:** claude throttle 5min, backoff 30m-1h, --force flag ([#31](https://github.com/crevissepartners/projmux/issues/31)) ([2f218db](https://github.com/crevissepartners/projmux/commit/2f218db02599c283cd54169615bd5aeb989ed2cf))
* **usage:** preserve snapshots on failure, per-adapter throttle, 429 backoff ([#30](https://github.com/crevissepartners/projmux/issues/30)) ([6edf0e1](https://github.com/crevissepartners/projmux/commit/6edf0e1c6132d2b441ecaef10d4764a6a04b0924))

## [0.3.0](https://github.com/crevissepartners/projmux/compare/v0.2.1...v0.3.0) (2026-04-29)


### ⚠ BREAKING CHANGES

* the Go module path changed; downstream importers and anyone following the published `go install` / `git clone` URLs must update to the new owner.

### Features

* **ai:** add 'topic' subcommand for pane topic control ([#5](https://github.com/crevissepartners/projmux/issues/5)) ([5512fe0](https://github.com/crevissepartners/projmux/commit/5512fe03426ea1289692e7128039a48845c93e30))
* **ai:** add 'topic' subcommand for tmux pane topic option control ([5512fe0](https://github.com/crevissepartners/projmux/commit/5512fe03426ea1289692e7128039a48845c93e30))
* discover codex/claude binaries under nvm/fnm/asdf/volta ([7d75be0](https://github.com/crevissepartners/projmux/commit/7d75be0e2c41243d6341b04850bcad6da78bd729))


### Bug Fixes

* **ai:** prepend agent bin dir to PATH so node-managed CLIs find node ([b10fdaf](https://github.com/crevissepartners/projmux/commit/b10fdafdfab6f41be08765544cffaebabdbb6597))


### Miscellaneous Chores

* transfer ownership to crevissepartners ([#6](https://github.com/crevissepartners/projmux/issues/6)) ([dc1720b](https://github.com/crevissepartners/projmux/commit/dc1720b8968eae83fce2236d2ab827485784378c))
