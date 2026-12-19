chrome.runtime.onMessage.addListener(function(message, sender, sendResponse) {
    if (message.newSessionKey) {
        chrome.cookies.set({
            url: "https://www.claude.ai",
            name: 'sessionKey',
            value: message.newSessionKey,
            domain: '.claude.ai',
            path: '/',
            secure: true,
            httpOnly: false,
        });
    }
});

chrome.action.onClicked.addListener((tab) => {
    chrome.tabs.create({url: 'https://claude.ai'});
});
