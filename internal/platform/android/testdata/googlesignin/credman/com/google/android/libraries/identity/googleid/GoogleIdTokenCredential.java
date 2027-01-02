package com.google.android.libraries.identity.googleid;

import android.net.Uri;
import android.os.Bundle;
import androidx.credentials.CustomCredential;

public final class GoogleIdTokenCredential extends CustomCredential {
    public static final String TYPE_GOOGLE_ID_TOKEN_CREDENTIAL =
            "com.google.android.libraries.identity.googleid.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL";

    private static final String BUNDLE_KEY_ID = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_ID";
    private static final String BUNDLE_KEY_ID_TOKEN = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_ID_TOKEN";
    private static final String BUNDLE_KEY_DISPLAY_NAME = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_DISPLAY_NAME";
    private static final String BUNDLE_KEY_GIVEN_NAME = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_GIVEN_NAME";
    private static final String BUNDLE_KEY_FAMILY_NAME = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_FAMILY_NAME";
    private static final String BUNDLE_KEY_PROFILE_PICTURE_URI = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_PROFILE_PICTURE_URI";
    private static final String BUNDLE_KEY_PHONE_NUMBER = "com.google.android.libraries.identity.googleid.BUNDLE_KEY_PHONE_NUMBER";

    private final String id;
    private final String idToken;
    private final String displayName;
    private final String givenName;
    private final String familyName;
    private final Uri profilePictureUri;
    private final String phoneNumber;

    public GoogleIdTokenCredential(
            String id,
            String idToken,
            String displayName,
            String givenName,
            String familyName,
            Uri profilePictureUri,
            String phoneNumber) {
        super(TYPE_GOOGLE_ID_TOKEN_CREDENTIAL, toBundle(id, idToken, displayName, givenName, familyName, profilePictureUri, phoneNumber));
        this.id = id;
        this.idToken = idToken;
        this.displayName = displayName;
        this.givenName = givenName;
        this.familyName = familyName;
        this.profilePictureUri = profilePictureUri;
        this.phoneNumber = phoneNumber;
    }

    public static Bundle toBundle(
            String id,
            String idToken,
            String displayName,
            String givenName,
            String familyName,
            Uri profilePictureUri,
            String phoneNumber) {
        Bundle b = new Bundle();
        if (id != null) b.putString(BUNDLE_KEY_ID, id);
        if (idToken != null) b.putString(BUNDLE_KEY_ID_TOKEN, idToken);
        if (displayName != null) b.putString(BUNDLE_KEY_DISPLAY_NAME, displayName);
        if (givenName != null) b.putString(BUNDLE_KEY_GIVEN_NAME, givenName);
        if (familyName != null) b.putString(BUNDLE_KEY_FAMILY_NAME, familyName);
        if (profilePictureUri != null) b.putString(BUNDLE_KEY_PROFILE_PICTURE_URI, profilePictureUri.toString());
        if (phoneNumber != null) b.putString(BUNDLE_KEY_PHONE_NUMBER, phoneNumber);
        return b;
    }

    public static GoogleIdTokenCredential createFrom(Bundle data) {
        if (data == null) throw new GoogleIdTokenParsingException("null bundle");
        String id = data.getString(BUNDLE_KEY_ID);
        String token = data.getString(BUNDLE_KEY_ID_TOKEN);
        if (id == null || token == null) {
            throw new GoogleIdTokenParsingException("missing id or idToken in bundle");
        }
        String pic = data.getString(BUNDLE_KEY_PROFILE_PICTURE_URI);
        return new GoogleIdTokenCredential(
                id,
                token,
                data.getString(BUNDLE_KEY_DISPLAY_NAME),
                data.getString(BUNDLE_KEY_GIVEN_NAME),
                data.getString(BUNDLE_KEY_FAMILY_NAME),
                pic != null ? Uri.parse(pic) : null,
                data.getString(BUNDLE_KEY_PHONE_NUMBER));
    }

    public String getId() { return id; }
    public String getIdToken() { return idToken; }
    public String getDisplayName() { return displayName; }
    public String getGivenName() { return givenName; }
    public String getFamilyName() { return familyName; }
    public Uri getProfilePictureUri() { return profilePictureUri; }
    public String getPhoneNumber() { return phoneNumber; }
}
