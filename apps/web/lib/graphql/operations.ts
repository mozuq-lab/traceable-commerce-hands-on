// Named GraphQL operations (plan section 8: learner-facing queries always
// carry an operation name so traces and logs can be grouped by it from M7).
// GraphQL Code Generator derives types for these documents — see
// __generated__/types.ts.

export const USER_DASHBOARD_QUERY = /* GraphQL */ `
  query UserDashboard($userId: ID!, $first: Int) {
    user(id: $userId) {
      id
      name
      points
      orders(first: $first) {
        id
        status
        createdAt
        items {
          quantity
          product {
            id
            name
            price
            stock
          }
        }
      }
    }
  }
`;

export const CREATE_ORDER_MUTATION = /* GraphQL */ `
  mutation CreateOrder($input: CreateOrderInput!) {
    createOrder(input: $input) {
      order {
        id
        status
        createdAt
        items {
          quantity
          unitPrice
        }
      }
    }
  }
`;
