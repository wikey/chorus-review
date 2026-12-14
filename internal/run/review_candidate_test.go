package run

// TestReviewControlRejectsNonCurrentApprovalWithoutMutation retired with the
// approval surface: approve_review and its not-approval-ready refusal belong
// to the approve-era journey the completed Review removes. A healthy
// Review-only run completes factually during sing, and the retained decision
// surface's refusals are covered by the 051 graph and projection tests.
