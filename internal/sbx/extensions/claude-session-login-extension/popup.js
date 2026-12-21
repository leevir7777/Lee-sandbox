document.addEventListener('DOMContentLoaded', function() {
    chrome.storage.sync.get(['sessionKey'], function(result) {
        if (result.sessionKey) {
            document.getElementById('newSessionKey').value = result.sessionKey;
        }
    });
});

document.getElementById('changeButton').addEventListener('click', function() {
    var newSessionKey = document.getElementById('newSessionKey').value;
    if (newSessionKey) {
        chrome.storage.sync.set({'sessionKey': newSessionKey}, function() {
            console.log('SessionKey is saved');
        });
        chrome.runtime.sendMessage({newSessionKey: newSessionKey});
    }
});

document.getElementById('visitButton').addEventListener('click', function() {
    chrome.storage.sync.get(['sessionKey'], function(result) {
        if (result.sessionKey) {
            updateCookieAndVisit(result.sessionKey);
        } else {
            console.log('No sessionKey found. Visiting without modification.');
            chrome.tabs.create({url: 'https://claude.ai'});
        }
    });
});

function updateCookieAndVisit(sessionKey) {
    chrome.cookies.set({
        url: "https://www.claude.ai",
        name: 'sessionKey',
        value: sessionKey,
        domain: '.claude.ai',
        path: '/',
        secure: true,
        httpOnly: false,
        expirationDate: Math.floor(Date.now() / 1000) + (3600 * 24 * 7) // Example: Expires in one week
    }, function(cookie) {
        console.log('Cookie set: ', cookie);
        chrome.tabs.create({url: 'https://claude.ai'});
    });
}
